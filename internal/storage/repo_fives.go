package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/dank/rl-api-utils/internal/contracts"
)

// Compile-time interface assertions for MatchFivesStore.
var (
	_ MatchFivesStore = (*SQLiteStore)(nil)
	_ MatchFivesStore = (*JSONStore)(nil)
)

// ErrInvalidFivesPayload indicates a malformed Low Five / High Five payload.
var ErrInvalidFivesPayload = errors.New("invalid fives payload")

const (
	maxFivesPlayersPerMatch = 32
	maxFivesEventsPerMatch  = 256
)

type fivesPlayerRow struct {
	playerID  string
	teamNum   int
	name      string
	onlineTok string
}

// NormalizeFivesPayload validates, deduplicates, and deterministically sorts a MatchFivesPayload.
func NormalizeFivesPayload(payload *contracts.MatchFivesPayload) (*contracts.MatchFivesPayload, error) {
	if payload == nil {
		return nil, fmt.Errorf("%w: payload cannot be nil", ErrInvalidFivesPayload)
	}
	if len(payload.Players) > maxFivesPlayersPerMatch {
		return nil, fmt.Errorf("%w: players exceeds limit %d", ErrInvalidFivesPayload, maxFivesPlayersPerMatch)
	}
	if len(payload.Events) > maxFivesEventsPerMatch {
		return nil, fmt.Errorf("%w: events exceeds limit %d", ErrInvalidFivesPayload, maxFivesEventsPerMatch)
	}

	players := make([]contracts.MatchPlayerFivesInput, 0, len(payload.Players))
	for _, p := range payload.Players {
		if p.LowFives < 0 || p.HighFives < 0 {
			return nil, fmt.Errorf("%w: negative fives count for player %q", ErrInvalidFivesPayload, p.PlayerName)
		}
		players = append(players, contracts.MatchPlayerFivesInput{
			PlayerID:   strings.TrimSpace(p.PlayerID),
			PlayerName: strings.TrimSpace(p.PlayerName),
			Team:       p.Team,
			LowFives:   p.LowFives,
			HighFives:  p.HighFives,
		})
	}

	type evKey struct {
		evType string
		frame  int
		name   string
	}
	seen := make(map[evKey]struct{}, len(payload.Events))
	events := make([]contracts.FivesEvent, 0, len(payload.Events))
	for _, ev := range payload.Events {
		evType := strings.ToLower(strings.TrimSpace(ev.Type))
		if evType != "low_five" && evType != "high_five" {
			return nil, fmt.Errorf("%w: invalid event type %q", ErrInvalidFivesPayload, ev.Type)
		}
		if ev.TimestampSeconds < 0 {
			return nil, fmt.Errorf("%w: negative event timestamp", ErrInvalidFivesPayload)
		}
		name := strings.TrimSpace(ev.PlayerName)
		key := evKey{evType: evType, frame: ev.Frame, name: strings.ToLower(name)}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		events = append(events, contracts.FivesEvent{
			Type:             evType,
			TimestampSeconds: ev.TimestampSeconds,
			Frame:            ev.Frame,
			PlayerName:       name,
			PlayerID:         strings.TrimSpace(ev.PlayerID),
			Team:             ev.Team,
		})
	}

	sort.Slice(events, func(i, j int) bool {
		if events[i].Frame != events[j].Frame {
			return events[i].Frame < events[j].Frame
		}
		if events[i].TimestampSeconds != events[j].TimestampSeconds {
			return events[i].TimestampSeconds < events[j].TimestampSeconds
		}
		if events[i].PlayerName != events[j].PlayerName {
			return events[i].PlayerName < events[j].PlayerName
		}
		return events[i].Type < events[j].Type
	})

	return &contracts.MatchFivesPayload{
		Players: players,
		Events:  events,
	}, nil
}

// SaveMatchFives idempotently persists per-player Low Fives/High Fives and celebration events for a match.
func (s *SQLiteStore) SaveMatchFives(ctx context.Context, matchGUID string, payload *contracts.MatchFivesPayload) (*MatchFivesUpdateResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, wrapContextErr(err)
	}
	matchGUID = strings.TrimSpace(matchGUID)
	if matchGUID == "" {
		return nil, ErrInvalidGUID
	}

	norm, err := NormalizeFivesPayload(payload)
	if err != nil {
		return nil, err
	}

	canonicalGUID := s.resolveExistingMatchGUID(ctx, matchGUID, "")
	var existsCount int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM matches WHERE match_guid = ?;", canonicalGUID).Scan(&existsCount); err != nil {
		return nil, fmt.Errorf("failed to verify match %s: %w", canonicalGUID, err)
	}
	if existsCount == 0 {
		return nil, ErrMatchNotFound
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to begin save fives tx: %w", err)
	}
	defer tx.Rollback()

	mpRows, err := loadMatchFivesPlayerRows(ctx, tx, canonicalGUID)
	if err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(ctx, "UPDATE match_players SET low_fives = 0, high_fives = 0 WHERE match_guid = ?;", canonicalGUID); err != nil {
		return nil, fmt.Errorf("failed to reset match_players fives for %s: %w", canonicalGUID, err)
	}

	matchedCounts := make(map[string][2]int, len(mpRows))
	usedRow := make([]bool, len(mpRows))
	totalLow, totalHigh := 0, 0

	for _, inP := range norm.Players {
		totalLow += inP.LowFives
		totalHigh += inP.HighFives
		if idx := matchFivesPlayerRow(mpRows, usedRow, inP.PlayerID, inP.PlayerName, inP.Team); idx >= 0 {
			usedRow[idx] = true
			pid := mpRows[idx].playerID
			cur := matchedCounts[pid]
			cur[0] += inP.LowFives
			cur[1] += inP.HighFives
			matchedCounts[pid] = cur
		}
	}

	evLow, evHigh := 0, 0
	for i := range norm.Events {
		ev := &norm.Events[i]
		if ev.Type == "low_five" {
			evLow++
		} else {
			evHigh++
		}
		if idx := matchFivesPlayerRow(mpRows, nil, ev.PlayerID, ev.PlayerName, ev.Team); idx >= 0 {
			if ev.PlayerID == "" || !strings.Contains(ev.PlayerID, "|") {
				ev.PlayerID = mpRows[idx].playerID
			}
			if ev.PlayerName == "" && mpRows[idx].name != "" {
				ev.PlayerName = mpRows[idx].name
			}
			if len(norm.Players) == 0 {
				pid := mpRows[idx].playerID
				cur := matchedCounts[pid]
				if ev.Type == "low_five" {
					cur[0]++
				} else {
					cur[1]++
				}
				matchedCounts[pid] = cur
			}
		}
	}

	if evLow > totalLow {
		totalLow = evLow
	}
	if evHigh > totalHigh {
		totalHigh = evHigh
	}

	playersUpdated := 0
	if len(matchedCounts) > 0 {
		stmt, prepErr := tx.PrepareContext(ctx, "UPDATE match_players SET low_fives = ?, high_fives = ? WHERE match_guid = ? AND player_id = ?;")
		if prepErr != nil {
			return nil, fmt.Errorf("failed to prepare match_players fives update: %w", prepErr)
		}
		defer stmt.Close()
		for pid, counts := range matchedCounts {
			res, execErr := stmt.ExecContext(ctx, counts[0], counts[1], canonicalGUID, pid)
			if execErr != nil {
				return nil, fmt.Errorf("failed to update fives for player %s in %s: %w", pid, canonicalGUID, execErr)
			}
			if n, _ := res.RowsAffected(); n > 0 {
				playersUpdated++
			}
		}
	}

	now := time.Now().UTC().Unix()
	eventsJSON := marshalFivesEventsJSON(norm.Events)
	if _, err := tx.ExecContext(ctx, `
		UPDATE matches
		SET low_fives = ?, high_fives = ?, fives_parsed = 1, fives_events_json = ?, updated_at = ?
		WHERE match_guid = ?;`,
		totalLow, totalHigh, eventsJSON, now, canonicalGUID,
	); err != nil {
		return nil, fmt.Errorf("failed to update match fives for %s: %w", canonicalGUID, err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit match fives tx: %w", err)
	}

	return &MatchFivesUpdateResult{
		MatchGUID:      canonicalGUID,
		LowFives:       totalLow,
		HighFives:      totalHigh,
		FivesParsed:    true,
		FivesEvents:    norm.Events,
		PlayersUpdated: playersUpdated,
	}, nil
}

// MarkMatchFivesParseError marks an unparsed match as fives_parsed = -1 so corrupt replays are not retried forever.
func (s *SQLiteStore) MarkMatchFivesParseError(ctx context.Context, matchGUID string) error {
	if err := ctx.Err(); err != nil {
		return wrapContextErr(err)
	}
	matchGUID = strings.TrimSpace(matchGUID)
	if matchGUID == "" {
		return ErrInvalidGUID
	}
	canonicalGUID := s.resolveExistingMatchGUID(ctx, matchGUID, "")
	now := time.Now().UTC().Unix()
	_, err := s.db.ExecContext(ctx, "UPDATE matches SET fives_parsed = -1, updated_at = ? WHERE match_guid = ? AND fives_parsed = 0;", now, canonicalGUID)
	return err
}

// ListMatchesPendingFives returns newest-first matches with fives_parsed = 0 that may have a replay file available.
func (s *SQLiteStore) ListMatchesPendingFives(ctx context.Context, limit int) ([]*MatchRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, wrapContextErr(err)
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	query := fmt.Sprintf(`
		SELECT %s FROM matches
		WHERE fives_parsed = 0
		  AND (local_file_path != '' OR replay_name != '' OR ballchasing_id != '')
		ORDER BY record_start_timestamp DESC, match_guid ASC
		LIMIT ?;`, matchSelectCols)
	rows, err := s.db.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list matches pending fives: %w", err)
	}
	defer rows.Close()
	return scanMatchRecords(rows)
}

// projectStoredFivesOntoMatchPlayers projects persisted match-level fives_events_json onto
// newly inserted match_players rows (e.g. when replay fives extraction ran before Ballchasing/stats
// inserted match_players) and enriches canonical player_ids back into matches.fives_events_json.
func (s *SQLiteStore) projectStoredFivesOntoMatchPlayers(ctx context.Context, matchGUID string) {
	if ctx.Err() != nil {
		return
	}
	canonicalGUID := s.resolveExistingMatchGUID(ctx, matchGUID, "")
	if canonicalGUID == "" {
		return
	}

	var fivesParsed int
	var fivesEventsRaw sql.NullString
	if err := s.db.QueryRowContext(ctx,
		"SELECT fives_parsed, fives_events_json FROM matches WHERE match_guid = ?;",
		canonicalGUID,
	).Scan(&fivesParsed, &fivesEventsRaw); err != nil {
		return
	}
	if fivesParsed != 1 || strings.TrimSpace(fivesEventsRaw.String) == "" {
		return
	}
	events := parseFivesEventsJSON(fivesEventsRaw.String)
	if len(events) == 0 {
		return
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()

	mpRows, err := loadMatchFivesPlayerRows(ctx, tx, canonicalGUID)
	if err != nil || len(mpRows) == 0 {
		return
	}

	matchedCounts := make(map[string][2]int, len(mpRows))
	eventsChanged := false
	for i := range events {
		ev := &events[i]
		idx := matchFivesPlayerRow(mpRows, nil, ev.PlayerID, ev.PlayerName, ev.Team)
		if idx < 0 {
			continue
		}
		if (ev.PlayerID == "" || !strings.Contains(ev.PlayerID, "|")) && ev.PlayerID != mpRows[idx].playerID {
			ev.PlayerID = mpRows[idx].playerID
			eventsChanged = true
		}
		if ev.PlayerName == "" && mpRows[idx].name != "" {
			ev.PlayerName = mpRows[idx].name
			eventsChanged = true
		}
		pid := mpRows[idx].playerID
		cur := matchedCounts[pid]
		switch strings.ToLower(strings.TrimSpace(ev.Type)) {
		case "low_five":
			cur[0]++
		case "high_five":
			cur[1]++
		}
		matchedCounts[pid] = cur
	}

	if len(matchedCounts) == 0 && !eventsChanged {
		return
	}

	if len(matchedCounts) > 0 {
		stmt, prepErr := tx.PrepareContext(ctx, `
			UPDATE match_players
			SET low_fives = CASE WHEN ? > low_fives THEN ? ELSE low_fives END,
			    high_fives = CASE WHEN ? > high_fives THEN ? ELSE high_fives END
			WHERE match_guid = ? AND player_id = ?;`)
		if prepErr != nil {
			return
		}
		defer stmt.Close()
		for pid, counts := range matchedCounts {
			if _, execErr := stmt.ExecContext(ctx, counts[0], counts[0], counts[1], counts[1], canonicalGUID, pid); execErr != nil {
				return
			}
		}
	}

	if eventsChanged {
		now := time.Now().UTC().Unix()
		if _, execErr := tx.ExecContext(ctx,
			"UPDATE matches SET fives_events_json = ?, updated_at = ? WHERE match_guid = ?;",
			marshalFivesEventsJSON(events), now, canonicalGUID,
		); execErr != nil {
			return
		}
	}

	_ = tx.Commit()
}

func loadMatchFivesPlayerRows(ctx context.Context, q interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, matchGUID string) ([]fivesPlayerRow, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT mp.player_id, mp.team_num, COALESCE(p.player_name, ''), mp.stats_json
		FROM match_players mp
		LEFT JOIN players p ON mp.player_id = p.player_id
		WHERE mp.match_guid = ?
		ORDER BY mp.team_num ASC, mp.player_id ASC;`, matchGUID)
	if err != nil {
		return nil, fmt.Errorf("failed to load match players for fives: %w", err)
	}
	defer rows.Close()

	var out []fivesPlayerRow
	for rows.Next() {
		var r fivesPlayerRow
		var statsJSON string
		if scanErr := rows.Scan(&r.playerID, &r.teamNum, &r.name, &statsJSON); scanErr != nil {
			return nil, fmt.Errorf("failed to scan match player row: %w", scanErr)
		}
		r.name = strings.TrimSpace(r.name)
		if r.name == "" && strings.TrimSpace(statsJSON) != "" {
			var rps ReplayPlayerStats
			if json.Unmarshal([]byte(statsJSON), &rps) == nil {
				r.name = strings.TrimSpace(rps.Name)
			}
		}
		r.onlineTok = strings.ToLower(extractOnlineToken(r.playerID))
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close()

	needReplayNames := false
	for _, r := range out {
		if r.name == "" {
			needReplayNames = true
			break
		}
	}
	if needReplayNames {
		var replayJSON string
		if q.QueryRowContext(ctx, "SELECT COALESCE(replay_stats_json, '') FROM matches WHERE match_guid = ?;", matchGUID).Scan(&replayJSON) == nil && strings.TrimSpace(replayJSON) != "" {
			var st ReplayMatchStats
			if json.Unmarshal([]byte(replayJSON), &st) == nil && len(st.Players) > 0 {
				for i := range out {
					if out[i].name != "" {
						continue
					}
					rIDLower := strings.ToLower(strings.TrimSpace(out[i].playerID))
					for _, rp := range st.Players {
						rpName := strings.TrimSpace(rp.Name)
						if rpName == "" {
							continue
						}
						rpID := strings.ToLower(strings.TrimSpace(rp.OnlineID))
						rpTok := strings.ToLower(extractOnlineToken(rpID))
						if rpTok == "" && rpID != "" && rpID != "0" && !strings.Contains(rpID, "|") {
							rpTok = rpID
						}
						if (rpID != "" && rpID != "0" && (rIDLower == rpID || (rpTok != "" && (out[i].onlineTok == rpTok || rIDLower == rpTok || strings.Contains(rIDLower, "|"+rpTok+"|"))))) ||
							(rp.Team == out[i].teamNum && strings.EqualFold(out[i].onlineTok, rpName)) {
							out[i].name = rpName
							break
						}
					}
				}
			}
		}
	}

	return out, nil
}

func matchFivesPlayerRow(rows []fivesPlayerRow, used []bool, playerID, playerName string, team int) int {
	inID := strings.ToLower(strings.TrimSpace(playerID))
	inTok := strings.ToLower(extractOnlineToken(inID))
	if inTok == "" && inID != "" && inID != "0" && !strings.Contains(inID, "|") {
		inTok = inID
	}
	inName := strings.ToLower(strings.TrimSpace(playerName))

	isAvail := func(i int) bool {
		return used == nil || !used[i]
	}

	// Tier 1: Exact PlayerID or online ID token match.
	if inID != "" && inID != "0" {
		for i, r := range rows {
			if !isAvail(i) {
				continue
			}
			rID := strings.ToLower(strings.TrimSpace(r.playerID))
			if rID == inID || (inTok != "" && (r.onlineTok == inTok || rID == inTok || strings.Contains(rID, "|"+inTok+"|"))) {
				return i
			}
		}
	}

	// Tier 2: Case-insensitive name + team match.
	if inName != "" {
		for i, r := range rows {
			if !isAvail(i) {
				continue
			}
			if r.teamNum == team && (strings.EqualFold(r.name, inName) || strings.EqualFold(r.onlineTok, inName)) {
				return i
			}
		}
		// Tier 3: Unique case-insensitive name match across teams.
		matched := -1
		for i, r := range rows {
			if !isAvail(i) {
				continue
			}
			if strings.EqualFold(r.name, inName) {
				if matched >= 0 {
					return -1
				}
				matched = i
			}
		}
		if matched >= 0 {
			return matched
		}
	}

	return -1
}

func parseFivesEventsJSON(raw string) []contracts.FivesEvent {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" || raw == "null" {
		return nil
	}
	var events []contracts.FivesEvent
	if err := json.Unmarshal([]byte(raw), &events); err != nil || len(events) == 0 {
		return nil
	}
	return events
}

func marshalFivesEventsJSON(events []contracts.FivesEvent) string {
	if len(events) == 0 {
		return ""
	}
	b, err := json.Marshal(events)
	if err != nil {
		return ""
	}
	return string(b)
}
