package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/dank/rl-api-utils/internal/contracts"
	"github.com/dank/rl-api-utils/internal/domain"
	"github.com/dank/rl-api-utils/internal/replayfives"
	"github.com/dank/rl-api-utils/internal/session"
	"github.com/dank/rl-api-utils/internal/storage"
)

const (
	defaultFivesExtractTimeout        = 45 * time.Second
	defaultFivesBackfillBatchSize     = 500
	defaultFivesBackfillThrottleIdle  = 50 * time.Millisecond
	defaultFivesBackfillThrottleGame  = 500 * time.Millisecond
)

// MatchFivesResponse is returned by POST /api/matches/{guid}/fives.
type MatchFivesResponse struct {
	Status         string                            `json:"status"`
	MatchGUID      string                            `json:"match_guid"`
	LowFives       int                               `json:"low_fives"`
	HighFives      int                               `json:"high_fives"`
	FivesParsed    bool                              `json:"fives_parsed"`
	FivesEvents    []contracts.FivesEvent            `json:"fives_events"`
	Players        []contracts.MatchPlayerFivesInput `json:"players,omitempty"`
	PlayersUpdated int                               `json:"players_updated"`
	Match          *storage.HistoricalMatchRecord    `json:"match,omitempty"`
}

func parseFivesRouteGUID(r *http.Request) (string, bool) {
	rawGUID := r.PathValue("guid")
	if rawGUID == "" {
		p := strings.TrimPrefix(r.URL.Path, "/api/matches/")
		rawGUID = strings.TrimSuffix(p, "/fives")
	}
	trimmed := strings.Trim(rawGUID, "/")
	if unescaped, err := url.PathUnescape(trimmed); err == nil {
		trimmed = unescaped
	}
	if strings.TrimSpace(trimmed) == "" {
		return "", false
	}
	clean, err := domain.SanitizePathSegment(trimmed)
	if err != nil {
		return "", false
	}
	return clean, true
}

// handlePostMatchFives handles POST /api/matches/{guid}/fives (idempotent viewer push-back).
func (d *Daemon) handlePostMatchFives(w http.ResponseWriter, r *http.Request) {
	guid, ok := parseFivesRouteGUID(r)
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "invalid match guid")
		return
	}
	if d.stateStore == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "storage unavailable")
		return
	}

	var payload contracts.MatchFivesPayload
	if !decodeJSONBody(w, r, &payload, false) {
		return
	}

	norm, err := storage.NormalizeFivesPayload(&payload)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	fivesStore, ok := d.stateStore.(storage.MatchFivesStore)
	if !ok {
		writeJSONError(w, http.StatusNotImplemented, "match fives persistence not supported by current store")
		return
	}

	res, err := fivesStore.SaveMatchFives(r.Context(), guid, norm)
	if err != nil {
		if isClientDisconnect(r.Context(), err) {
			return
		}
		if errors.Is(err, storage.ErrInvalidGUID) || errors.Is(err, storage.ErrInvalidFivesPayload) {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, storage.ErrMatchNotFound) {
			if sessMatch := d.findMatchInSessions(r.Context(), guid); sessMatch != nil {
				d.handleSessionOnlyFivesPush(w, r, sessMatch, norm)
				return
			}
			writeJSONError(w, http.StatusNotFound, "match not found")
			return
		}
		d.logger.Error("failed to save match fives", slog.String("guid", guid), slog.Any("error", err))
		writeJSONError(w, http.StatusInternalServerError, "failed to save match fives")
		return
	}

	enriched := d.loadEnrichedMatchRecord(r.Context(), res.MatchGUID)
	d.notifySessionFivesUpdated(r.Context(), res.MatchGUID, enriched, norm)

	events := res.FivesEvents
	if events == nil {
		events = []contracts.FivesEvent{}
	}
	d.writeJSONResponse(w, r, http.StatusOK, MatchFivesResponse{
		Status:         "ok",
		MatchGUID:      res.MatchGUID,
		LowFives:       res.LowFives,
		HighFives:      res.HighFives,
		FivesParsed:    res.FivesParsed,
		FivesEvents:    events,
		Players:        normalizedResponseFivesPlayers(norm),
		PlayersUpdated: res.PlayersUpdated,
		Match:          enriched,
	}, "error encoding match fives response")
}

func normalizedResponseFivesPlayers(norm *contracts.MatchFivesPayload) []contracts.MatchPlayerFivesInput {
	if norm == nil {
		return nil
	}
	if len(norm.Players) > 0 {
		out := make([]contracts.MatchPlayerFivesInput, len(norm.Players))
		copy(out, norm.Players)
		return out
	}
	if len(norm.Events) == 0 {
		return nil
	}
	type aggKey struct {
		id   string
		name string
		team int
	}
	order := make([]aggKey, 0, len(norm.Events))
	byKey := make(map[aggKey]*contracts.MatchPlayerFivesInput, len(norm.Events))
	for _, ev := range norm.Events {
		k := aggKey{
			id:   strings.ToLower(strings.TrimSpace(ev.PlayerID)),
			name: strings.ToLower(strings.TrimSpace(ev.PlayerName)),
			team: ev.Team,
		}
		entry, exists := byKey[k]
		if !exists {
			entry = &contracts.MatchPlayerFivesInput{
				PlayerID:   strings.TrimSpace(ev.PlayerID),
				PlayerName: strings.TrimSpace(ev.PlayerName),
				Team:       ev.Team,
			}
			byKey[k] = entry
			order = append(order, k)
		}
		switch strings.ToLower(strings.TrimSpace(ev.Type)) {
		case "low_five":
			entry.LowFives++
		case "high_five":
			entry.HighFives++
		}
	}
	out := make([]contracts.MatchPlayerFivesInput, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	return out
}

func (d *Daemon) handleSessionOnlyFivesPush(
	w http.ResponseWriter,
	r *http.Request,
	sessMatch *session.SessionMatchDetail,
	norm *contracts.MatchFivesPayload,
) {
	totalLow, totalHigh := 0, 0
	for _, p := range norm.Players {
		totalLow += p.LowFives
		totalHigh += p.HighFives
	}
	evLow, evHigh := 0, 0
	for _, ev := range norm.Events {
		if ev.Type == "low_five" {
			evLow++
		} else {
			evHigh++
		}
	}
	if evLow > totalLow {
		totalLow = evLow
	}
	if evHigh > totalHigh {
		totalHigh = evHigh
	}

	if d.sessionTracker != nil {
		d.sessionTracker.AttachMatchFives(sessMatch.MatchGUID, norm)
	}

	events := norm.Events
	if events == nil {
		events = []contracts.FivesEvent{}
	}
	respPlayers := normalizedResponseFivesPlayers(norm)
	d.writeJSONResponse(w, r, http.StatusOK, MatchFivesResponse{
		Status:         "ok",
		MatchGUID:      sessMatch.MatchGUID,
		LowFives:       totalLow,
		HighFives:      totalHigh,
		FivesParsed:    true,
		FivesEvents:    events,
		Players:        respPlayers,
		PlayersUpdated: len(respPlayers),
	}, "error encoding session-only match fives response")
}

func (d *Daemon) loadEnrichedMatchRecord(ctx context.Context, matchGUID string) *storage.HistoricalMatchRecord {
	if d.stateStore == nil || strings.TrimSpace(matchGUID) == "" {
		return nil
	}
	m, err := d.stateStore.GetMatch(ctx, matchGUID)
	if err != nil || m == nil {
		return nil
	}
	hist := &storage.HistoricalMatchRecord{
		MatchRecord: *m,
		Result:      "unknown",
	}
	if m.ReplayStatsJSON != "" {
		var st storage.ReplayMatchStats
		if json.Unmarshal([]byte(m.ReplayStatsJSON), &st) == nil {
			hist.Stats = &st
		}
	}
	if enricher, ok := d.stateStore.(matchStatsEnricher); ok {
		hist.Stats = enricher.EnrichMatchStatsWithPlayers(ctx, m.MatchGUID, m.Playlist, m, hist.Stats)
	}
	localTeam := d.resolveMatchLocalTeam(ctx, m.MatchGUID, hist.Stats)
	hist.Result = computeMatchOutcome(m, localTeam)
	return hist
}

func (d *Daemon) notifySessionFivesUpdated(
	ctx context.Context,
	matchGUID string,
	enriched *storage.HistoricalMatchRecord,
	norm *contracts.MatchFivesPayload,
) {
	if d.sessionTracker == nil || !d.sessionTracker.HasMatch(matchGUID) {
		return
	}
	if enriched != nil && enriched.Stats != nil && len(enriched.Stats.Players) > 0 {
		d.sessionTracker.AttachReplayTelemetry(matchGUID, enriched.Stats)
		return
	}
	if norm != nil && d.sessionTracker.AttachMatchFives(matchGUID, norm) {
		return
	}
	if d.sessionTracker.Broadcaster() != nil {
		summary := d.enrichSessionTelemetry(ctx, d.sessionTracker.GetSessionSummary())
		d.sessionTracker.Broadcaster().Broadcast(session.SessionEvent{
			Event: session.EventSessionUpdate,
			Data:  summary,
		})
	}
}

// extractMatchFivesAsync schedules a deduplicated background WASM parse for a replay file
// without delaying HTTP streaming to the 3D Replay Viewer.
func (d *Daemon) extractMatchFivesAsync(canonicalGUID, filePath string) {
	if d.fivesExtractor == nil || d.stateStore == nil {
		return
	}
	fivesStore, ok := d.stateStore.(storage.MatchFivesStore)
	if !ok {
		return
	}
	key := normalizeMatchGUIDKey(canonicalGUID)
	if key == "" || strings.TrimSpace(filePath) == "" {
		return
	}
	baseCtx := d.daemonContext()
	if baseCtx.Err() != nil {
		return
	}

	d.fivesFlightMu.Lock()
	if d.fivesInFlight == nil {
		d.fivesInFlight = make(map[string]struct{})
	}
	if _, busy := d.fivesInFlight[key]; busy {
		d.fivesFlightMu.Unlock()
		return
	}
	d.fivesInFlight[key] = struct{}{}
	d.wg.Add(1)
	d.fivesFlightMu.Unlock()

	go func() {
		defer func() {
			d.fivesFlightMu.Lock()
			delete(d.fivesInFlight, key)
			d.fivesFlightMu.Unlock()
			d.wg.Done()
		}()

		extractCtx, cancel := context.WithTimeout(baseCtx, defaultFivesExtractTimeout)
		defer cancel()
		_ = d.extractAndPersistFives(extractCtx, fivesStore, canonicalGUID, filePath, false)
	}()
}

func (d *Daemon) extractAndPersistFives(
	ctx context.Context,
	fivesStore storage.MatchFivesStore,
	matchGUID string,
	filePath string,
	markParseErrorOnFail bool,
) bool {
	payload, err := d.fivesExtractor.ExtractFile(ctx, filePath)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return false
		}
		if markParseErrorOnFail && (errors.Is(err, replayfives.ErrParseFailed) || errors.Is(err, replayfives.ErrInvalidHeader)) {
			_ = fivesStore.MarkMatchFivesParseError(ctx, matchGUID)
		}
		d.logger.Warn("background replay fives extraction failed",
			slog.String("guid", matchGUID),
			slog.String("path", filePath),
			slog.Any("error", err),
		)
		return false
	}

	res, err := fivesStore.SaveMatchFives(ctx, matchGUID, payload)
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, storage.ErrMatchNotFound) {
			d.logger.Warn("failed to persist extracted fives",
				slog.String("guid", matchGUID),
				slog.Any("error", err),
			)
		}
		return false
	}

	if d.sessionTracker != nil && d.sessionTracker.HasMatch(res.MatchGUID) {
		enriched := d.loadEnrichedMatchRecord(ctx, res.MatchGUID)
		d.notifySessionFivesUpdated(ctx, res.MatchGUID, enriched, payload)
	}
	return true
}

// startFivesBackfill runs a single non-blocking startup pass over existing local/cached replays
// with fives_parsed == 0, throttling gently while Rocket League is running.
func (d *Daemon) startFivesBackfill(ctx context.Context) {
	if d.fivesExtractor == nil || d.stateStore == nil || ctx.Err() != nil {
		return
	}
	fivesStore, ok := d.stateStore.(storage.MatchFivesStore)
	if !ok {
		return
	}

	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		d.runFivesBackfillPass(ctx, fivesStore)
	}()
}

func (d *Daemon) runFivesBackfillPass(ctx context.Context, fivesStore storage.MatchFivesStore) {
	pending, err := fivesStore.ListMatchesPendingFives(ctx, defaultFivesBackfillBatchSize)
	if err != nil || len(pending) == 0 {
		return
	}

	idleDelay := d.fivesBackfillThrottleIdle
	if idleDelay <= 0 {
		idleDelay = defaultFivesBackfillThrottleIdle
	}
	activeDelay := d.fivesBackfillThrottleActive
	if activeDelay <= 0 {
		activeDelay = defaultFivesBackfillThrottleGame
	}

	parsedCount, missingCount, failedCount := 0, 0, 0
	for _, rec := range pending {
		if ctx.Err() != nil {
			return
		}
		if rec == nil || rec.FivesParsed || rec.FivesParseFailed {
			continue
		}

		bcID, _ := extractBallchasingInfo(rec)
		localPath, _, _ := d.findLocalReplayFile(rec, rec.MatchGUID, bcID)
		if localPath == "" {
			missingCount++
			continue
		}

		delay := idleDelay
		if d.isGameActive() {
			delay = activeDelay
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		extractCtx, cancel := context.WithTimeout(ctx, defaultFivesExtractTimeout)
		ok := d.extractAndPersistFives(extractCtx, fivesStore, rec.MatchGUID, localPath, true)
		cancel()
		if ok {
			parsedCount++
		} else {
			failedCount++
		}
	}

	if parsedCount > 0 || failedCount > 0 {
		d.logger.Info("startup low/high fives replay backfill complete",
			slog.Int("parsed", parsedCount),
			slog.Int("skipped_missing", missingCount),
			slog.Int("failed", failedCount),
		)
	}
}
