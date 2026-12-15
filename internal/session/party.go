package session

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/dank/rl-api-utils/internal/contracts"
	"github.com/dank/rl-api-utils/internal/domain"
	"github.com/dank/rl-api-utils/internal/playertrack"
	"github.com/dank/rl-api-utils/internal/storage"
)

type partyTeammateAcc struct {
	key              string
	playerID         string
	platform         string
	name             string
	isInCurrentMatch bool
	completedGames   int
	wins             int
	losses           int
	score            int
	goals            int
	assists          int
	saves            int
	shots            int
	demos            int
	lowFives         int
	highFives        int
	latestPlaylistID int
	activeRank       *contracts.PlayerPlaylistRank
	activeRanks      map[string]contracts.PlayerPlaylistRank
	fallbackRanks    map[string]contracts.PlayerPlaylistRank
}

func normalizePartyPlatform(platform string) string {
	p := strings.ToLower(strings.TrimSpace(platform))
	p = strings.TrimPrefix(p, "onlineplatform_")
	switch p {
	case "ps4", "psn", "psynet", "playstation":
		return "playstation"
	case "xboxone", "xbox":
		return "xbox"
	case "nnx", "nintendo", "switch":
		return "switch"
	default:
		return p
	}
}

func canonicalPartyPlayerKey(playerID, platform string) string {
	trimmed := strings.TrimSpace(playerID)
	if trimmed == "" || domain.IsBotID(trimmed) {
		return ""
	}
	if parsed, err := domain.ParsePrimaryID(trimmed); err == nil {
		if parsed.IsBot {
			return ""
		}
		acc := strings.ToLower(strings.TrimSpace(parsed.AccountID))
		if acc == "" || acc == "0" {
			return ""
		}
		plat := normalizePartyPlatform(parsed.Platform)
		if plat == "" || plat == "unknown" {
			plat = normalizePartyPlatform(platform)
		}
		if plat == "" {
			plat = "unknown"
		}
		return fmt.Sprintf("%s|%s|%d", plat, acc, parsed.Splitscreen)
	}
	acc := strings.ToLower(trimmed)
	if acc == "0" {
		return ""
	}
	plat := normalizePartyPlatform(platform)
	if plat != "" && plat != "unknown" {
		return fmt.Sprintf("%s|%s|0", plat, acc)
	}
	return acc
}

func resolveKnownLocalTeam(m *SessionMatchDetail, localSet map[string]bool) (int, bool) {
	if m == nil {
		return 0, false
	}
	if m.LocalTeam != nil && (*m.LocalTeam == 0 || *m.LocalTeam == 1) {
		return *m.LocalTeam, true
	}
	for _, p := range m.Players {
		if p.IsLocal || matchesLocalID(localSet, p.Platform, p.PlayerID) {
			if p.TeamNum == 0 || p.TeamNum == 1 {
				return p.TeamNum, true
			}
		}
	}
	return 0, false
}

func activeMatchEligibleForParty(activeMatch *playertrack.CurrentMatchResponse, completedGUIDs map[string]struct{}) bool {
	if activeMatch == nil || !activeMatch.ActiveMatch || activeMatch.MatchEnded {
		return false
	}
	if activeMatch.LocalTeam == nil || (*activeMatch.LocalTeam != 0 && *activeMatch.LocalTeam != 1) {
		return false
	}
	guid := strings.ToLower(strings.TrimSpace(activeMatch.MatchGUID))
	if guid != "" {
		if _, alreadyCompleted := completedGUIDs[guid]; alreadyCompleted {
			return false
		}
	}
	return true
}

func mergeTeammateIdentity(acc *partyTeammateAcc, playerID, platform, name string) {
	pid := strings.TrimSpace(playerID)
	if pid != "" {
		if acc.playerID == "" || (!strings.Contains(acc.playerID, "|") && strings.Contains(pid, "|")) {
			acc.playerID = pid
		}
	}
	plat := strings.TrimSpace(platform)
	if plat != "" && !strings.EqualFold(plat, "Unknown") {
		acc.platform = plat
	} else if acc.platform == "" && plat != "" {
		acc.platform = plat
	}
	if trimmedName := strings.TrimSpace(name); trimmedName != "" {
		acc.name = trimmedName
	}
}

func buildFallbackPlaylistRank(playlistID int, playlistName string, p SessionMatchPlayer) *contracts.PlayerPlaylistRank {
	if playlistID <= 0 || (p.Tier <= 0 && p.MMR <= 0 && strings.TrimSpace(p.RankName) == "") {
		return nil
	}
	rankName := strings.TrimSpace(p.RankName)
	shortRank := strings.TrimSpace(p.ShortRank)
	if shortRank == "" && p.Tier > 0 {
		div := p.Division
		if p.Tier < 22 && div == 0 {
			div = 1
		}
		shortRank = storage.FormatShortRankName(p.Tier, div)
	}
	if rankName == "" && p.Tier > 0 {
		div := p.Division
		if p.Tier < 22 && div == 0 {
			div = 1
		}
		rankName = storage.FormatRankName(p.Tier, div)
	}
	return &contracts.PlayerPlaylistRank{
		PlaylistID:   playlistID,
		PlaylistName: resolvePlaylistName(playlistID, playlistName),
		Tier:         p.Tier,
		Division:     p.Division,
		RankName:     rankName,
		ShortRank:    shortRank,
		MMR:          p.MMR,
	}
}

func resolvePartyTeammateRanks(
	acc *partyTeammateAcc,
	activePlaylistID int,
	store storage.StateStore,
) (*contracts.PlayerPlaylistRank, map[string]contracts.PlayerPlaylistRank) {
	ranks := make(map[string]contracts.PlayerPlaylistRank, len(acc.fallbackRanks)+len(acc.activeRanks))
	for k, v := range acc.fallbackRanks {
		ranks[k] = v
	}

	if len(acc.activeRanks) == 0 && store != nil && strings.TrimSpace(acc.playerID) != "" {
		if pRec, err := store.GetPlayer(context.Background(), acc.playerID); err == nil && pRec != nil {
			if raw := strings.TrimSpace(pRec.RanksJSON); raw != "" && raw != "{}" {
				if parsed, pErr := playertrack.ParseRanksJSON(raw); pErr == nil {
					for k, v := range parsed {
						ranks[k] = v
					}
				}
			}
		}
	}

	for k, v := range acc.activeRanks {
		ranks[k] = v
	}

	var currentRank *contracts.PlayerPlaylistRank
	if acc.isInCurrentMatch && acc.activeRank != nil {
		cp := *acc.activeRank
		currentRank = &cp
	} else if acc.isInCurrentMatch && activePlaylistID > 0 {
		if r, ok := ranks[strconv.Itoa(activePlaylistID)]; ok {
			cp := r
			currentRank = &cp
		}
	}
	if currentRank == nil && acc.latestPlaylistID > 0 {
		if r, ok := ranks[strconv.Itoa(acc.latestPlaylistID)]; ok {
			cp := r
			currentRank = &cp
		}
	}
	if currentRank == nil && acc.activeRank != nil {
		cp := *acc.activeRank
		currentRank = &cp
	}
	if currentRank != nil && currentRank.PlaylistID > 0 {
		pKey := strconv.Itoa(currentRank.PlaylistID)
		if _, exists := ranks[pKey]; !exists {
			ranks[pKey] = *currentRank
		}
	}

	if len(ranks) == 0 {
		return currentRank, nil
	}
	return currentRank, ranks
}

// resolveLocalPlayerRanks performs a single primary-key lookup against storage.GetPlayer
// to hydrate cached per-playlist ranks for the local player (matching party teammate fallback).
func resolveLocalPlayerRanks(
	localIDs, preloadedLocalIDs []string,
	activeMatch *playertrack.CurrentMatchResponse,
	store storage.StateStore,
) map[string]playertrack.PlayerPlaylistRank {
	if store == nil {
		return nil
	}
	candidates := make([]string, 0, len(localIDs)+len(preloadedLocalIDs)+2)
	seen := make(map[string]struct{}, len(localIDs)+len(preloadedLocalIDs)+2)
	addCandidate := func(id string) {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			return
		}
		lower := strings.ToLower(trimmed)
		if _, dup := seen[lower]; dup {
			return
		}
		seen[lower] = struct{}{}
		candidates = append(candidates, trimmed)
	}
	for _, id := range localIDs {
		addCandidate(id)
	}
	if activeMatch != nil {
		if activeMatch.LocalPlayer != nil {
			addCandidate(activeMatch.LocalPlayer.PlayerID)
		}
		for _, id := range activeMatch.LocalPlayerIDs {
			addCandidate(id)
		}
	}
	for _, id := range preloadedLocalIDs {
		addCandidate(id)
	}
	if len(candidates) == 0 {
		if ids, err := store.GetLocalPlayerIDs(context.Background()); err == nil {
			for _, id := range ids {
				addCandidate(id)
			}
		}
	}
	for _, id := range candidates {
		pRec, err := store.GetPlayer(context.Background(), id)
		if err != nil || pRec == nil {
			continue
		}
		raw := strings.TrimSpace(pRec.RanksJSON)
		if raw == "" || raw == "{}" {
			continue
		}
		if parsed, pErr := playertrack.ParseRanksJSON(raw); pErr == nil && len(parsed) > 0 {
			out := make(map[string]playertrack.PlayerPlaylistRank, len(parsed))
			for k, v := range parsed {
				out[k] = v
			}
			return out
		}
	}
	if mmrHist, err := store.ListMMRHistory(context.Background(), 0, 50); err == nil && len(mmrHist) > 0 {
		out := make(map[string]playertrack.PlayerPlaylistRank)
		for _, r := range mmrHist {
			if r == nil || r.PlaylistID <= 0 || (r.MMR <= 0 && r.Tier <= 0) {
				continue
			}
			pKey := strconv.Itoa(r.PlaylistID)
			if _, exists := out[pKey]; exists {
				continue
			}
			div := storage.Resolve1BasedDivision(r.Division, "")
			if r.Tier > 0 && r.Tier < 22 && div == 0 {
				div = 1
			}
			out[pKey] = playertrack.PlayerPlaylistRank{
				PlaylistID:   r.PlaylistID,
				PlaylistName: storage.FormatPlaylistName(r.PlaylistID),
				Tier:         r.Tier,
				Division:     div,
				RankName:     storage.FormatRankName(r.Tier, div),
				ShortRank:    storage.FormatShortRankName(r.Tier, div),
				MMR:          float64(r.MMR),
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// computeSessionPartyTeammates detects non-bot, non-local teammates who appeared on the local
// player's team in at least 2 matches across the current session (completed matches + active match).
// Returned box stats and W-L tallies aggregate completed same-team matches for apples-to-apples
// parity with SessionResponse.ForStats.
func computeSessionPartyTeammates(
	matches []*SessionMatchDetail,
	activeMatch *playertrack.CurrentMatchResponse,
	localSet map[string]bool,
	store storage.StateStore,
) []contracts.PartyTeammateSessionStats {
	if len(matches) == 0 {
		return nil
	}

	byKey := make(map[string]*partyTeammateAcc)
	completedGUIDs := make(map[string]struct{}, len(matches))

	for _, m := range matches {
		if m == nil {
			continue
		}
		guid := strings.ToLower(strings.TrimSpace(m.MatchGUID))
		if guid != "" {
			if _, dup := completedGUIDs[guid]; dup {
				continue
			}
			completedGUIDs[guid] = struct{}{}
		}

		localTeam, knownTeam := resolveKnownLocalTeam(m, localSet)
		if !knownTeam {
			continue
		}

		matchTeammates := make(map[string]SessionMatchPlayer)
		for _, p := range m.Players {
			if p.IsBot || domain.IsBotID(p.PlayerID) || p.IsLocal || matchesLocalID(localSet, p.Platform, p.PlayerID) {
				continue
			}
			if p.TeamNum != localTeam {
				continue
			}
			key := canonicalPartyPlayerKey(p.PlayerID, p.Platform)
			if key == "" {
				continue
			}
			if existing, dup := matchTeammates[key]; dup {
				if p.Stats.Score > existing.Stats.Score {
					if p.LowFives == 0 && existing.LowFives > 0 {
						p.LowFives = existing.LowFives
					}
					if p.HighFives == 0 && existing.HighFives > 0 {
						p.HighFives = existing.HighFives
					}
					matchTeammates[key] = p
				} else {
					if existing.LowFives == 0 && p.LowFives > 0 {
						existing.LowFives = p.LowFives
					}
					if existing.HighFives == 0 && p.HighFives > 0 {
						existing.HighFives = p.HighFives
					}
					matchTeammates[key] = existing
				}
				continue
			}
			matchTeammates[key] = p
		}

		for key, p := range matchTeammates {
			acc, ok := byKey[key]
			if !ok {
				acc = &partyTeammateAcc{
					key:           key,
					fallbackRanks: make(map[string]contracts.PlayerPlaylistRank),
				}
				byKey[key] = acc
			}
			mergeTeammateIdentity(acc, p.PlayerID, p.Platform, p.Name)
			acc.completedGames++

			res := strings.ToLower(strings.TrimSpace(m.Result))
			switch res {
			case "victory":
				acc.wins++
			case "defeat":
				acc.losses++
			default:
				if p.Won != nil {
					if *p.Won {
						acc.wins++
					} else {
						acc.losses++
					}
				}
			}

			acc.score += p.Stats.Score
			acc.goals += p.Stats.Goals
			acc.assists += p.Stats.Assists
			acc.saves += p.Stats.Saves
			acc.shots += p.Stats.Shots
			acc.demos += p.Stats.Demos
			if p.LowFives > 0 {
				acc.lowFives += p.LowFives
			}
			if p.HighFives > 0 {
				acc.highFives += p.HighFives
			}

			if m.PlaylistID > 0 {
				acc.latestPlaylistID = m.PlaylistID
				if r := buildFallbackPlaylistRank(m.PlaylistID, m.PlaylistName, p); r != nil {
					acc.fallbackRanks[strconv.Itoa(m.PlaylistID)] = *r
				}
			}
		}
	}

	var activePlaylistID int
	if activeMatchEligibleForParty(activeMatch, completedGUIDs) {
		localTeam := *activeMatch.LocalTeam
		activePlaylistID = activeMatch.PlaylistID
		seenActive := make(map[string]bool, len(activeMatch.Teammates))

		for _, lp := range activeMatch.Teammates {
			if lp.IsBot || domain.IsBotID(lp.PlayerID) || lp.IsLocal || matchesLocalID(localSet, lp.Platform, lp.PlayerID) {
				continue
			}
			if lp.TeamNum != localTeam {
				continue
			}
			key := canonicalPartyPlayerKey(lp.PlayerID, lp.Platform)
			if key == "" || seenActive[key] {
				continue
			}
			seenActive[key] = true

			acc, exists := byKey[key]
			if !exists {
				continue
			}
			acc.isInCurrentMatch = true
			mergeTeammateIdentity(acc, lp.PlayerID, lp.Platform, lp.Name)
			if lp.CurrentRank != nil {
				cp := *lp.CurrentRank
				acc.activeRank = &cp
			}
			if len(lp.Ranks) > 0 {
				acc.activeRanks = make(map[string]contracts.PlayerPlaylistRank, len(lp.Ranks))
				for k, v := range lp.Ranks {
					acc.activeRanks[k] = v
				}
			}
		}
	}

	out := make([]contracts.PartyTeammateSessionStats, 0, len(byKey))
	for _, acc := range byKey {
		totalSameTeam := acc.completedGames
		if acc.isInCurrentMatch {
			totalSameTeam++
		}
		if totalSameTeam < 2 || acc.completedGames <= 0 {
			continue
		}

		currentRank, ranks := resolvePartyTeammateRanks(acc, activePlaylistID, store)
		fg := float64(acc.completedGames)
		var shootingPct float64
		if acc.shots > 0 {
			shootingPct = domain.RoundFloat((float64(acc.goals)/float64(acc.shots))*100.0, 1)
		}

		out = append(out, contracts.PartyTeammateSessionStats{
			PlayerID:         acc.playerID,
			Platform:         acc.platform,
			Name:             acc.name,
			IsInCurrentMatch: acc.isInCurrentMatch,
			GamesTogether:    acc.completedGames,
			WinsTogether:     acc.wins,
			LossesTogether:   acc.losses,
			WinRate:          domain.ComputeWinRate(acc.wins, acc.wins+acc.losses),
			Score:            acc.score,
			Goals:            acc.goals,
			Assists:          acc.assists,
			Saves:            acc.saves,
			Shots:            acc.shots,
			Demos:            acc.demos,
			LowFives:         acc.lowFives,
			HighFives:        acc.highFives,
			AvgScore:         domain.RoundFloat(float64(acc.score)/fg, 1),
			AvgGoals:         domain.RoundFloat(float64(acc.goals)/fg, 2),
			AvgAssists:       domain.RoundFloat(float64(acc.assists)/fg, 2),
			AvgSaves:         domain.RoundFloat(float64(acc.saves)/fg, 2),
			AvgShots:         domain.RoundFloat(float64(acc.shots)/fg, 2),
			AvgDemos:         domain.RoundFloat(float64(acc.demos)/fg, 2),
			ShootingPct:      shootingPct,
			CurrentRank:      currentRank,
			Ranks:            ranks,
		})
	}

	if len(out) == 0 {
		return nil
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].IsInCurrentMatch != out[j].IsInCurrentMatch {
			return out[i].IsInCurrentMatch
		}
		if out[i].GamesTogether != out[j].GamesTogether {
			return out[i].GamesTogether > out[j].GamesTogether
		}
		if out[i].WinsTogether != out[j].WinsTogether {
			return out[i].WinsTogether > out[j].WinsTogether
		}
		if out[i].AvgScore != out[j].AvgScore {
			return out[i].AvgScore > out[j].AvgScore
		}
		ni, nj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if ni != nj {
			return ni < nj
		}
		return strings.ToLower(out[i].PlayerID) < strings.ToLower(out[j].PlayerID)
	})

	return out
}

func clonePartyTeammates(src []contracts.PartyTeammateSessionStats) []contracts.PartyTeammateSessionStats {
	if src == nil {
		return nil
	}
	dst := make([]contracts.PartyTeammateSessionStats, len(src))
	for i, pt := range src {
		cp := pt
		if pt.CurrentRank != nil {
			cr := *pt.CurrentRank
			cp.CurrentRank = &cr
		}
		if pt.Ranks != nil {
			cp.Ranks = make(map[string]contracts.PlayerPlaylistRank, len(pt.Ranks))
			for k, v := range pt.Ranks {
				cp.Ranks[k] = v
			}
		}
		dst[i] = cp
	}
	return dst
}

// computeActivePartySignatureLocked returns a lightweight fingerprint of detected session party
// teammates and their active-match status/rank so RecordActiveMatch can emit EventSessionUpdate
// immediately when party membership or party ranks change, without spamming on mid-game stat ticks.
// Caller must hold s.mu.
func (s *SessionTracker) computeActivePartySignatureLocked() string {
	if len(s.matches) == 0 {
		return ""
	}
	localIDs := s.getLocalPlayerIDsLocked()
	if s.currentMatch != nil {
		localIDs = append(localIDs, s.currentMatch.LocalPlayerIDs...)
		if s.currentMatch.LocalPlayer != nil && strings.TrimSpace(s.currentMatch.LocalPlayer.PlayerID) != "" {
			localIDs = append(localIDs, s.currentMatch.LocalPlayer.PlayerID)
		}
	}
	localSet := buildLocalIDSet(localIDs, nil, nil)
	party := computeSessionPartyTeammates(s.matches, s.currentMatch, localSet, nil)
	if len(party) == 0 {
		return ""
	}
	var b strings.Builder
	for i, pt := range party {
		if i > 0 {
			b.WriteByte(';')
		}
		var tier, div int
		var mmr float64
		if pt.CurrentRank != nil {
			tier = pt.CurrentRank.Tier
			div = pt.CurrentRank.Division
			mmr = pt.CurrentRank.MMR
		}
		fmt.Fprintf(&b, "%s:%t:%d:%s:%d:%d:%.0f:%d",
			canonicalPartyPlayerKey(pt.PlayerID, pt.Platform),
			pt.IsInCurrentMatch,
			pt.GamesTogether,
			pt.Name,
			tier,
			div,
			mmr,
			len(pt.Ranks),
		)
	}
	return b.String()
}
