package session

import (
	"strings"

	"github.com/dank/rl-api-utils/internal/contracts"
	"github.com/dank/rl-api-utils/internal/storage"
)

func normalizeMatchGUIDKey(guid string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(guid), "-", ""))
}

func extractSessionOnlineToken(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "0" {
		return ""
	}
	if strings.Contains(s, "|") {
		parts := strings.Split(s, "|")
		if len(parts) >= 2 {
			tok := strings.TrimSpace(parts[1])
			if tok != "" && tok != "0" {
				return tok
			}
		}
		return ""
	}
	return s
}

func cloneFivesEvents(events []contracts.FivesEvent) []contracts.FivesEvent {
	if len(events) == 0 {
		return nil
	}
	cp := make([]contracts.FivesEvent, len(events))
	copy(cp, events)
	return cp
}

func computeFivesTotals(norm *contracts.MatchFivesPayload) (int, int) {
	if norm == nil {
		return 0, 0
	}
	totalLow, totalHigh := 0, 0
	for _, p := range norm.Players {
		totalLow += p.LowFives
		totalHigh += p.HighFives
	}
	evLow, evHigh := 0, 0
	for _, ev := range norm.Events {
		switch strings.ToLower(strings.TrimSpace(ev.Type)) {
		case "low_five":
			evLow++
		case "high_five":
			evHigh++
		}
	}
	if evLow > totalLow {
		totalLow = evLow
	}
	if evHigh > totalHigh {
		totalHigh = evHigh
	}
	return totalLow, totalHigh
}

// AttachMatchFives merges ONLY Low/High Fives fields onto the matching session match entry
// (and into an existing in-memory replayTelemetry entry if already present) without fabricating
// a zeroed ReplayMatchStats or clobbering existing box stats.
func (s *SessionTracker) AttachMatchFives(matchGUID string, payload *contracts.MatchFivesPayload) bool {
	guid := strings.TrimSpace(matchGUID)
	if guid == "" || payload == nil {
		return false
	}
	norm, err := storage.NormalizeFivesPayload(payload)
	if err != nil {
		return false
	}

	targetKey := normalizeMatchGUIDKey(guid)
	if targetKey == "" {
		return false
	}
	totalLow, totalHigh := computeFivesTotals(norm)

	s.mu.Lock()
	matched := false
	for _, m := range s.matches {
		if m != nil && normalizeMatchGUIDKey(m.MatchGUID) == targetKey {
			matched = true
			m.LowFives = totalLow
			m.HighFives = totalHigh
			m.FivesParsed = true
			m.FivesEvents = cloneFivesEvents(norm.Events)
			applyFivesPayloadToSessionMatch(m, norm)
		}
	}

	seenTelemetry := make(map[*storage.ReplayMatchStats]struct{})
	for k, st := range s.replayTelemetry {
		if st == nil {
			continue
		}
		if normalizeMatchGUIDKey(k) != targetKey && normalizeMatchGUIDKey(st.MatchGUID) != targetKey {
			continue
		}
		if _, dup := seenTelemetry[st]; dup {
			continue
		}
		seenTelemetry[st] = struct{}{}
		matched = true
		st.LowFives = totalLow
		st.HighFives = totalHigh
		st.FivesParsed = true
		st.FivesEvents = cloneFivesEvents(norm.Events)
		applyFivesPayloadToReplayStats(st, norm)
	}

	if !matched {
		s.mu.Unlock()
		return false
	}

	s.lastActivePartySig = s.computeActivePartySignatureLocked()
	rec := s.buildSessionRecordLocked(nil)
	s.mu.Unlock()

	s.saveRecordToStore(rec)
	s.broadcastSummaryUpdate()
	return true
}

func matchSessionPlayerIndex(players []SessionMatchPlayer, used []bool, playerID, playerName string, team int) int {
	inID := strings.ToLower(strings.TrimSpace(playerID))
	inTok := extractSessionOnlineToken(inID)
	inName := strings.ToLower(strings.TrimSpace(playerName))

	isAvail := func(i int) bool {
		return used == nil || !used[i]
	}

	if inID != "" && inID != "0" {
		for i := range players {
			if !isAvail(i) {
				continue
			}
			pID := strings.ToLower(strings.TrimSpace(players[i].PlayerID))
			pTok := extractSessionOnlineToken(pID)
			if pID == inID || (inTok != "" && (pTok == inTok || pID == inTok || strings.Contains(pID, "|"+inTok+"|"))) {
				return i
			}
		}
	}

	if inName != "" {
		for i := range players {
			if !isAvail(i) {
				continue
			}
			pTok := extractSessionOnlineToken(players[i].PlayerID)
			if players[i].TeamNum == team && (strings.EqualFold(strings.TrimSpace(players[i].Name), inName) || strings.EqualFold(pTok, inName)) {
				return i
			}
		}
		matched := -1
		for i := range players {
			if !isAvail(i) {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(players[i].Name), inName) {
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

func matchReplayPlayerIndex(players []storage.ReplayPlayerStats, used []bool, playerID, playerName string, team int) int {
	inID := strings.ToLower(strings.TrimSpace(playerID))
	inTok := extractSessionOnlineToken(inID)
	inName := strings.ToLower(strings.TrimSpace(playerName))

	isAvail := func(i int) bool {
		return used == nil || !used[i]
	}

	if inID != "" && inID != "0" {
		for i := range players {
			if !isAvail(i) {
				continue
			}
			pID := strings.ToLower(strings.TrimSpace(players[i].OnlineID))
			pTok := extractSessionOnlineToken(pID)
			if pID == inID || (inTok != "" && (pTok == inTok || pID == inTok || strings.Contains(pID, "|"+inTok+"|"))) {
				return i
			}
		}
	}

	if inName != "" {
		for i := range players {
			if !isAvail(i) {
				continue
			}
			pTok := extractSessionOnlineToken(players[i].OnlineID)
			if players[i].Team == team && (strings.EqualFold(strings.TrimSpace(players[i].Name), inName) || strings.EqualFold(pTok, inName)) {
				return i
			}
		}
		matched := -1
		for i := range players {
			if !isAvail(i) {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(players[i].Name), inName) {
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

func applyFivesPayloadToSessionMatch(m *SessionMatchDetail, norm *contracts.MatchFivesPayload) {
	if m == nil || norm == nil || len(m.Players) == 0 {
		return
	}
	for i := range m.Players {
		m.Players[i].LowFives = 0
		m.Players[i].HighFives = 0
	}

	used := make([]bool, len(m.Players))
	for _, inP := range norm.Players {
		if idx := matchSessionPlayerIndex(m.Players, used, inP.PlayerID, inP.PlayerName, inP.Team); idx >= 0 {
			used[idx] = true
			m.Players[idx].LowFives += inP.LowFives
			m.Players[idx].HighFives += inP.HighFives
		}
	}

	for i := range m.FivesEvents {
		ev := &m.FivesEvents[i]
		idx := matchSessionPlayerIndex(m.Players, nil, ev.PlayerID, ev.PlayerName, ev.Team)
		if idx < 0 {
			continue
		}
		if (ev.PlayerID == "" || !strings.Contains(ev.PlayerID, "|")) && m.Players[idx].PlayerID != "" {
			ev.PlayerID = m.Players[idx].PlayerID
		}
		if ev.PlayerName == "" && m.Players[idx].Name != "" {
			ev.PlayerName = m.Players[idx].Name
		}
		if len(norm.Players) == 0 {
			switch strings.ToLower(strings.TrimSpace(ev.Type)) {
			case "low_five":
				m.Players[idx].LowFives++
			case "high_five":
				m.Players[idx].HighFives++
			}
		}
	}
}

func applyFivesPayloadToReplayStats(st *storage.ReplayMatchStats, norm *contracts.MatchFivesPayload) {
	if st == nil || norm == nil || len(st.Players) == 0 {
		return
	}
	for i := range st.Players {
		st.Players[i].LowFives = 0
		st.Players[i].HighFives = 0
	}

	used := make([]bool, len(st.Players))
	for _, inP := range norm.Players {
		if idx := matchReplayPlayerIndex(st.Players, used, inP.PlayerID, inP.PlayerName, inP.Team); idx >= 0 {
			used[idx] = true
			st.Players[idx].LowFives += inP.LowFives
			st.Players[idx].HighFives += inP.HighFives
		}
	}

	if len(norm.Players) == 0 {
		for _, ev := range st.FivesEvents {
			idx := matchReplayPlayerIndex(st.Players, nil, ev.PlayerID, ev.PlayerName, ev.Team)
			if idx < 0 {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(ev.Type)) {
			case "low_five":
				st.Players[idx].LowFives++
			case "high_five":
				st.Players[idx].HighFives++
			}
		}
	}

	for i := range st.Players {
		if st.Players[i].Core != nil {
			st.Players[i].Core.LowFives = st.Players[i].LowFives
			st.Players[i].Core.HighFives = st.Players[i].HighFives
		}
	}
}

func matchesSessionPlayerToReplay(sp *SessionMatchPlayer, rp *storage.ReplayPlayerStats) bool {
	if sp == nil || rp == nil {
		return false
	}
	pIDLower := strings.ToLower(strings.TrimSpace(sp.PlayerID))
	pTok := extractSessionOnlineToken(pIDLower)
	rpIDLower := strings.ToLower(strings.TrimSpace(rp.OnlineID))
	rpTok := extractSessionOnlineToken(rpIDLower)

	if rpIDLower != "" && rpIDLower != "0" {
		if rpIDLower == pIDLower ||
			(pTok != "" && rpTok != "" && pTok == rpTok) ||
			strings.Contains(pIDLower, "|"+rpIDLower+"|") ||
			strings.Contains(rpIDLower, "|"+pIDLower+"|") {
			return true
		}
	}
	pNameLower := strings.ToLower(strings.TrimSpace(sp.Name))
	rpNameLower := strings.ToLower(strings.TrimSpace(rp.Name))
	if pNameLower != "" && rpNameLower == pNameLower && rp.Team == sp.TeamNum {
		return true
	}
	if sp.IsLocal && rp.IsLocal && rp.Team == sp.TeamNum {
		return true
	}
	return false
}

func hydrateSessionMatchFives(m *SessionMatchDetail, hm *storage.HistoricalMatchRecord, telemetry *storage.ReplayMatchStats) {
	if m == nil {
		return
	}
	if hm != nil && (hm.FivesParsed || hm.LowFives > 0 || hm.HighFives > 0 || len(hm.FivesEvents) > 0) {
		m.LowFives = hm.LowFives
		m.HighFives = hm.HighFives
		m.FivesParsed = hm.FivesParsed
		if len(hm.FivesEvents) > 0 {
			m.FivesEvents = cloneFivesEvents(hm.FivesEvents)
		}
	}
	if telemetry != nil && (telemetry.FivesParsed || telemetry.LowFives > 0 || telemetry.HighFives > 0 || len(telemetry.FivesEvents) > 0) {
		if telemetry.FivesParsed || !m.FivesParsed {
			m.LowFives = telemetry.LowFives
			m.HighFives = telemetry.HighFives
			m.FivesParsed = m.FivesParsed || telemetry.FivesParsed
		}
		if len(telemetry.FivesEvents) > 0 {
			m.FivesEvents = cloneFivesEvents(telemetry.FivesEvents)
		}
	}
	if len(m.Players) == 0 {
		return
	}
	if telemetry == nil || len(telemetry.Players) == 0 {
		if len(m.FivesEvents) == 0 {
			return
		}
		for i := range m.Players {
			sp := &m.Players[i]
			pIDLower := strings.ToLower(strings.TrimSpace(sp.PlayerID))
			pTok := extractSessionOnlineToken(pIDLower)
			pNameLower := strings.ToLower(strings.TrimSpace(sp.Name))
			var lf, hf int
			for _, ev := range m.FivesEvents {
				evIDLower := strings.ToLower(strings.TrimSpace(ev.PlayerID))
				evTok := extractSessionOnlineToken(evIDLower)
				evNameLower := strings.ToLower(strings.TrimSpace(ev.PlayerName))
				matched := (evIDLower != "" && evIDLower != "0" && (evIDLower == pIDLower || (pTok != "" && evTok == pTok) || strings.Contains(pIDLower, "|"+evIDLower+"|"))) ||
					(pNameLower != "" && evNameLower == pNameLower && ev.Team == sp.TeamNum)
				if !matched {
					continue
				}
				switch strings.ToLower(strings.TrimSpace(ev.Type)) {
				case "low_five":
					lf++
				case "high_five":
					hf++
				}
			}
			if lf > sp.LowFives {
				sp.LowFives = lf
			}
			if hf > sp.HighFives {
				sp.HighFives = hf
			}
		}
		return
	}
	for i := range m.Players {
		sp := &m.Players[i]
		for j := range telemetry.Players {
			rp := &telemetry.Players[j]
			if matchesSessionPlayerToReplay(sp, rp) {
				if rp.LowFives > 0 || m.FivesParsed {
					sp.LowFives = rp.LowFives
				}
				if rp.HighFives > 0 || m.FivesParsed {
					sp.HighFives = rp.HighFives
				}
				break
			}
		}
	}
}
