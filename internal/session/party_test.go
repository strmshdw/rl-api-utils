package session_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/dank/rl-api-utils/internal/contracts"
	"github.com/dank/rl-api-utils/internal/playertrack"
	"github.com/dank/rl-api-utils/internal/session"
	"github.com/dank/rl-api-utils/internal/storage"
)

func partyTestMatch(
	guid string,
	playlistID int,
	result string,
	active bool,
	overtime bool,
	localTeam int,
	teammates []playertrack.LobbyPlayer,
	opponents []playertrack.LobbyPlayer,
) *playertrack.CurrentMatchResponse {
	lt := localTeam
	var wt *int
	switch result {
	case "victory":
		w := localTeam
		wt = &w
	case "defeat":
		w := 1 - localTeam
		wt = &w
	}
	return &playertrack.CurrentMatchResponse{
		ActiveMatch:    active,
		MatchEnded:     !active,
		MatchGUID:      guid,
		PlaylistID:     playlistID,
		PlaylistName:   playertrack.FormatPlaylist(playlistID),
		IsOvertime:     overtime,
		LocalTeam:      &lt,
		WinnerTeam:     wt,
		Result:         result,
		LocalPlayerIDs: []string{"Steam|local_1|0"},
		LocalPlayer: &playertrack.LobbyPlayer{
			PlayerID: "Steam|local_1|0",
			Platform: "Steam",
			Name:     "LocalHero",
			TeamNum:  localTeam,
			IsLocal:  true,
			Stats: playertrack.PlayerStatsSummary{
				Score: 420, Goals: 2, Assists: 1, Saves: 2, Shots: 4, Demos: 1,
			},
		},
		Teammates: teammates,
		Opponents: opponents,
		UpdatedAt: time.Now().UTC(),
	}
}

func TestPartyDetection_SingleMatchAndOpponentThenTeammateExcluded(t *testing.T) {
	tr := session.NewSessionTracker()
	tr.SetLocalPlayerIDs([]string{"Steam|local_1|0"})

	// Match 1: FriendA on our team, OppB on opposing team, plus an AI bot and spectator.
	m1 := partyTestMatch(
		"p-guid-1", 11, "victory", false, false, 0,
		[]playertrack.LobbyPlayer{
			{
				PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 0,
				Stats: playertrack.PlayerStatsSummary{Score: 380, Goals: 1, Assists: 2, Saves: 1, Shots: 3, Demos: 1},
			},
			{
				PlayerID: "Unknown|0|0", Platform: "Unknown", Name: "Maverick", TeamNum: 0, IsBot: true,
				Stats: playertrack.PlayerStatsSummary{Score: 100},
			},
		},
		[]playertrack.LobbyPlayer{
			{
				PlayerID: "Steam|opp_b|0", Platform: "Steam", Name: "OppB", TeamNum: 1,
				Stats: playertrack.PlayerStatsSummary{Score: 290, Goals: 1},
			},
		},
	)
	m1.Spectators = []playertrack.LobbyPlayer{
		{PlayerID: "Steam|spec_1|0", Platform: "Steam", Name: "SpecGuy", TeamNum: 255},
	}
	tr.ConcludeMatch(m1)

	// After only 1 completed game, nobody qualifies as a party teammate yet.
	s1 := tr.GetSessionSummary()
	if len(s1.PartyTeammates) != 0 {
		t.Fatalf("expected 0 party teammates after 1 match, got %+v", s1.PartyTeammates)
	}

	// Match 2 (active): OppB (who was an opponent in Match 1) + bot + spectator on our team.
	// OppB only has 1 same-team match -> MUST NOT be recognized as a party teammate.
	m2Active := partyTestMatch(
		"p-guid-2", 11, "", true, false, 0,
		[]playertrack.LobbyPlayer{
			{PlayerID: "Steam|opp_b|0", Platform: "Steam", Name: "OppB", TeamNum: 0},
			{PlayerID: "Unknown|0|0", Platform: "Unknown", Name: "Maverick", TeamNum: 0, IsBot: true},
		},
		[]playertrack.LobbyPlayer{
			{PlayerID: "Steam|opp_c|0", Platform: "Steam", Name: "OppC", TeamNum: 1},
		},
	)
	m2Active.Spectators = []playertrack.LobbyPlayer{
		{PlayerID: "Steam|spec_1|0", Platform: "Steam", Name: "SpecGuy", TeamNum: 255},
	}
	tr.RecordActiveMatch(m2Active)

	s2 := tr.GetSessionSummary()
	if len(s2.PartyTeammates) != 0 {
		t.Fatalf("expected OppB/bot/spectator not to qualify as party teammates, got %+v", s2.PartyTeammates)
	}
}

func TestPartyDetection_ImmediateRecognitionOnSecondLiveMatch(t *testing.T) {
	tr := session.NewSessionTracker()
	tr.SetLocalPlayerIDs([]string{"Steam|local_1|0"})

	// Match 1 completed with FriendA on team 0 (victory), plus replay fives attached.
	m1 := partyTestMatch(
		"live-duo-1", 11, "victory", false, false, 0,
		[]playertrack.LobbyPlayer{
			{
				PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 0,
				Stats: playertrack.PlayerStatsSummary{Score: 510, Goals: 2, Assists: 1, Saves: 3, Shots: 4, Demos: 2},
			},
		},
		[]playertrack.LobbyPlayer{
			{PlayerID: "Steam|opp_1|0", Platform: "Steam", Name: "Opp1", TeamNum: 1},
		},
	)
	tr.ConcludeMatch(m1)
	tr.AttachReplayTelemetry("live-duo-1", &storage.ReplayMatchStats{
		MatchGUID:   "live-duo-1",
		MapName:     "DFHStadium_P",
		Playlist:    11,
		FivesParsed: true,
		LowFives:    2,
		HighFives:   1,
		Players: []storage.ReplayPlayerStats{
			{Name: "LocalHero", Platform: "Steam", OnlineID: "local_1", Team: 0, IsLocal: true, LowFives: 1},
			{Name: "FriendA", Platform: "Epic", OnlineID: "friend_a", Team: 0, LowFives: 1, HighFives: 1},
		},
	})

	// Match 2 starts LIVE (kickoff 0-0 stats) with FriendA on team 1 and live PsyNet rank populated.
	liveRank11 := contracts.PlayerPlaylistRank{
		PlaylistID:   11,
		PlaylistName: "Ranked Doubles (2v2)",
		Tier:         15,
		Division:     2,
		RankName:     "Champion III Division III",
		ShortRank:    "C3 · Div III",
		MMR:          1382,
	}
	liveRank13 := contracts.PlayerPlaylistRank{
		PlaylistID:   13,
		PlaylistName: "Ranked Standard (3v3)",
		Tier:         14,
		Division:     1,
		RankName:     "Champion II Division II",
		ShortRank:    "C2 · Div II",
		MMR:          1245,
	}
	m2Active := partyTestMatch(
		"live-duo-2", 11, "", true, false, 1,
		[]playertrack.LobbyPlayer{
			{
				PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA_Live", TeamNum: 1,
				Stats:       playertrack.PlayerStatsSummary{}, // kickoff 0-0 must NOT dilute Game 1 averages
				CurrentRank: &liveRank11,
				Ranks: playertrack.PlayerRanksSnapshot{
					"11": liveRank11,
					"13": liveRank13,
				},
			},
		},
		[]playertrack.LobbyPlayer{
			{PlayerID: "Steam|opp_2|0", Platform: "Steam", Name: "Opp2", TeamNum: 0},
		},
	)
	tr.RecordActiveMatch(m2Active)

	summary := tr.GetSessionSummary()
	if len(summary.PartyTeammates) != 1 {
		t.Fatalf("expected 1 immediately detected party teammate, got %d (%+v)", len(summary.PartyTeammates), summary.PartyTeammates)
	}
	pt := summary.PartyTeammates[0]
	if pt.PlayerID != "Epic|friend_a|0" || pt.Name != "FriendA_Live" || pt.Platform != "Epic" {
		t.Errorf("unexpected party teammate identity: %+v", pt)
	}
	if !pt.IsInCurrentMatch {
		t.Errorf("expected IsInCurrentMatch=true")
	}
	if pt.GamesTogether != 1 || pt.WinsTogether != 1 || pt.LossesTogether != 0 || pt.WinRate != 100.0 {
		t.Errorf("unexpected W-L tallies: games=%d wins=%d losses=%d wr=%.1f", pt.GamesTogether, pt.WinsTogether, pt.LossesTogether, pt.WinRate)
	}
	if pt.Score != 510 || pt.Goals != 2 || pt.Assists != 1 || pt.Saves != 3 || pt.Shots != 4 || pt.Demos != 2 {
		t.Errorf("unexpected totals: %+v", pt)
	}
	if pt.LowFives != 1 || pt.HighFives != 1 {
		t.Errorf("expected LowFives=1 HighFives=1, got %d/%d", pt.LowFives, pt.HighFives)
	}
	if pt.AvgScore != 510.0 || pt.AvgGoals != 2.0 || pt.AvgAssists != 1.0 || pt.AvgSaves != 3.0 || pt.AvgShots != 4.0 || pt.AvgDemos != 2.0 || pt.ShootingPct != 50.0 {
		t.Errorf("unexpected averages (should not be diluted by live 0-0 game): %+v", pt)
	}
	if pt.CurrentRank == nil || pt.CurrentRank.MMR != 1382 || pt.CurrentRank.Tier != 15 {
		t.Errorf("expected live CurrentRank hydrated (1382 MMR), got %+v", pt.CurrentRank)
	}
	if len(pt.Ranks) != 2 || pt.Ranks["13"].MMR != 1245 {
		t.Errorf("expected full Ranks map hydrated, got %+v", pt.Ranks)
	}
}

func TestPartyDetection_MultiTeammateSortingLeftPartyAndOpponentGuard(t *testing.T) {
	tr := session.NewSessionTracker()
	tr.SetLocalPlayerIDs([]string{"Steam|local_1|0"})

	// Games 1-3 with FriendA (2W-1L); Games 2-3 also with FriendB (1W-1L).
	tr.ConcludeMatch(partyTestMatch("g1", 13, "victory", false, false, 0,
		[]playertrack.LobbyPlayer{
			{PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 0, Stats: playertrack.PlayerStatsSummary{Score: 400, Goals: 2, Shots: 4}},
		}, nil))
	tr.ConcludeMatch(partyTestMatch("g2", 13, "victory", false, false, 0,
		[]playertrack.LobbyPlayer{
			{PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 0, Stats: playertrack.PlayerStatsSummary{Score: 300, Goals: 1, Shots: 2}},
			{PlayerID: "Steam|friend_b|0", Platform: "Steam", Name: "FriendB", TeamNum: 0, Stats: playertrack.PlayerStatsSummary{Score: 500, Goals: 2, Assists: 1, Shots: 5}},
		}, nil))
	tr.ConcludeMatch(partyTestMatch("g3", 13, "defeat", false, false, 0,
		[]playertrack.LobbyPlayer{
			{PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 0, Stats: playertrack.PlayerStatsSummary{Score: 200, Goals: 0, Shots: 3}},
			{PlayerID: "Steam|friend_b|0", Platform: "Steam", Name: "FriendB", TeamNum: 0, Stats: playertrack.PlayerStatsSummary{Score: 250, Goals: 1, Saves: 2, Shots: 2}},
		}, nil))

	// Game 4 (active): FriendB is on our team, FriendA queued on the OPPOSING team!
	tr.RecordActiveMatch(partyTestMatch("g4", 11, "", true, false, 0,
		[]playertrack.LobbyPlayer{
			{PlayerID: "Steam|friend_b|0", Platform: "Steam", Name: "FriendB", TeamNum: 0},
		},
		[]playertrack.LobbyPlayer{
			{PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 1, Stats: playertrack.PlayerStatsSummary{Score: 999, Goals: 9}},
		},
	))

	s := tr.GetSessionSummary()
	if len(s.PartyTeammates) != 2 {
		t.Fatalf("expected 2 party teammates, got %d", len(s.PartyTeammates))
	}
	// Active teammate FriendB must sort before inactive FriendA despite fewer completed games.
	if s.PartyTeammates[0].Name != "FriendB" || !s.PartyTeammates[0].IsInCurrentMatch {
		t.Fatalf("expected FriendB first (active), got %+v", s.PartyTeammates[0])
	}
	if s.PartyTeammates[1].Name != "FriendA" || s.PartyTeammates[1].IsInCurrentMatch {
		t.Fatalf("expected FriendA second (not on our team in active match), got %+v", s.PartyTeammates[1])
	}
	fa := s.PartyTeammates[1]
	if fa.GamesTogether != 3 || fa.WinsTogether != 2 || fa.LossesTogether != 1 || fa.WinRate != 66.7 {
		t.Errorf("unexpected FriendA W-L: %+v", fa)
	}
	// FriendA's score must stay 900 (400+300+200), avg 300.0, shooting 3/9 = 33.3% (ignoring opposing Game 4!).
	if fa.Score != 900 || fa.AvgScore != 300.0 || fa.Goals != 3 || fa.Shots != 9 || fa.ShootingPct != 33.3 {
		t.Errorf("unexpected FriendA stats: %+v", fa)
	}
}

func TestPartyDetection_RankFallbackStoreAndMatchSnapshot(t *testing.T) {
	ctx := context.Background()
	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "party_ranks.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	// Persist StoreBuddy's ranks in SQLite players table.
	if err := store.UpsertPlayer(ctx, &storage.PlayerRecord{
		PlayerID:    "Steam|store_buddy|0",
		Platform:    "Steam",
		PlayerName:  "StoreBuddy",
		RanksJSON:   `{"11":{"playlist_id":11,"playlist_name":"Ranked Doubles (2v2)","tier":16,"division":1,"rank_name":"Grand Champion I Division II","short_rank":"GC1 · Div II","mmr":1480}}`,
		FirstSeenAt: time.Now().UTC(),
		LastSeenAt:  time.Now().UTC(),
	}); err != nil {
		t.Fatalf("UpsertPlayer: %v", err)
	}

	tr := session.NewSessionTracker(session.WithStateStore(store))
	tr.SetLocalPlayerIDs([]string{"Steam|local_1|0"})

	snapRank := &playertrack.PlayerPlaylistRank{
		PlaylistID: 11, PlaylistName: "Ranked Doubles (2v2)",
		Tier: 12, Division: 2, RankName: "Diamond III Division III", ShortRank: "D3 · Div III", MMR: 1035,
	}
	for _, guid := range []string{"r1", "r2"} {
		tr.ConcludeMatch(partyTestMatch(guid, 11, "victory", false, false, 0,
			[]playertrack.LobbyPlayer{
				{PlayerID: "Steam|store_buddy|0", Platform: "Steam", Name: "StoreBuddy", TeamNum: 0},
				{PlayerID: "Epic|snap_buddy|0", Platform: "Epic", Name: "SnapBuddy", TeamNum: 0, CurrentRank: snapRank},
			}, nil))
	}

	s := tr.GetSessionSummary()
	if len(s.PartyTeammates) != 2 {
		t.Fatalf("expected 2 party teammates, got %d", len(s.PartyTeammates))
	}
	byName := map[string]contracts.PartyTeammateSessionStats{}
	for _, pt := range s.PartyTeammates {
		byName[pt.Name] = pt
	}
	sb := byName["StoreBuddy"]
	if sb.CurrentRank == nil || sb.CurrentRank.MMR != 1480 || sb.CurrentRank.Tier != 16 {
		t.Errorf("expected StoreBuddy rank hydrated from StateStore (1480 MMR), got %+v", sb.CurrentRank)
	}
	snb := byName["SnapBuddy"]
	if snb.CurrentRank == nil || snb.CurrentRank.MMR != 1035 || snb.CurrentRank.Tier != 12 {
		t.Errorf("expected SnapBuddy rank synthesized from completed match snapshot (1035 MMR), got %+v", snb.CurrentRank)
	}
}

func TestPartyDetection_CanonicalPlatformNormalizationAndDeepClone(t *testing.T) {
	tr := session.NewSessionTracker()
	tr.SetLocalPlayerIDs([]string{"Steam|local_1|0"})

	// Match 1 concluded with replay-style platform prefix ("OnlinePlatform_PlayStation").
	tr.ConcludeMatch(partyTestMatch("norm-1", 11, "victory", false, false, 0,
		[]playertrack.LobbyPlayer{
			{PlayerID: "OnlinePlatform_PlayStation|psn_pal|0", Platform: "OnlinePlatform_PlayStation", Name: "PSNPal", TeamNum: 0, Stats: playertrack.PlayerStatsSummary{Score: 440, Goals: 2}},
		}, nil))

	// Match 2 active with StatsAPI platform ("PlayStation").
	liveR := contracts.PlayerPlaylistRank{PlaylistID: 11, Tier: 13, Division: 0, MMR: 1120, RankName: "Champion I Division I", ShortRank: "C1 · Div I"}
	tr.RecordActiveMatch(partyTestMatch("norm-2", 11, "", true, false, 0,
		[]playertrack.LobbyPlayer{
			{
				PlayerID: "PlayStation|psn_pal|0", Platform: "PlayStation", Name: "PSNPal", TeamNum: 0,
				CurrentRank: &liveR,
				Ranks:       playertrack.PlayerRanksSnapshot{"11": liveR},
			},
		}, nil))

	s1 := tr.GetSessionSummary()
	if len(s1.PartyTeammates) != 1 || !s1.PartyTeammates[0].IsInCurrentMatch {
		t.Fatalf("expected cross-platform-prefix normalization to match PSNPal, got %+v", s1.PartyTeammates)
	}

	// Verify DeepClone immunity on PartyTeammates.
	cloned := s1.DeepClone()
	cloned.PartyTeammates[0].Name = "MUTATED"
	cloned.PartyTeammates[0].CurrentRank.MMR = 9999
	cloned.PartyTeammates[0].Ranks["11"] = contracts.PlayerPlaylistRank{MMR: 9999}

	if s1.PartyTeammates[0].Name == "MUTATED" || s1.PartyTeammates[0].CurrentRank.MMR == 9999 || s1.PartyTeammates[0].Ranks["11"].MMR == 9999 {
		t.Fatalf("DeepClone mutation leaked into original SessionResponse: %+v", s1.PartyTeammates[0])
	}
}

func TestPartyDetection_FilterSessionSummaryScoping(t *testing.T) {
	tr := session.NewSessionTracker()
	tr.SetLocalPlayerIDs([]string{"Steam|local_1|0"})

	// Game 1: Casual 2v2 (playlist 2) with FriendA.
	tr.ConcludeMatch(partyTestMatch("f-casual-1", 2, "victory", false, false, 0,
		[]playertrack.LobbyPlayer{
			{PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 0, Stats: playertrack.PlayerStatsSummary{Score: 600, Goals: 3}},
		}, nil))
	// Game 2: Active Ranked 2v2 (playlist 11) with FriendA.
	tr.RecordActiveMatch(partyTestMatch("f-ranked-2", 11, "", true, false, 0,
		[]playertrack.LobbyPlayer{
			{PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 0},
		}, nil))

	unfiltered := tr.GetSessionSummary()
	if len(unfiltered.PartyTeammates) != 1 {
		t.Fatalf("expected cross-playlist unfiltered session to detect FriendA, got %+v", unfiltered.PartyTeammates)
	}

	scopedRanked := session.FilterSessionSummary(unfiltered, "11", 0, 0, nil)
	if len(scopedRanked.PartyTeammates) != 0 {
		t.Fatalf("expected Ranked-11-only scoped session (0 completed ranked games) to have 0 party teammates, got %+v", scopedRanked.PartyTeammates)
	}

	// Now conclude 2 Ranked 2v2 games with FriendA and confirm FilterSessionSummary isolates stats to Ranked 2v2.
	tr.ConcludeMatch(partyTestMatch("f-ranked-2", 11, "victory", false, false, 0,
		[]playertrack.LobbyPlayer{
			{PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 0, Stats: playertrack.PlayerStatsSummary{Score: 300, Goals: 1}},
		}, nil))
	tr.ConcludeMatch(partyTestMatch("f-ranked-3", 11, "defeat", false, false, 0,
		[]playertrack.LobbyPlayer{
			{PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 0, Stats: playertrack.PlayerStatsSummary{Score: 500, Goals: 2}},
		}, nil))

	scopedAfter := session.FilterSessionSummary(tr.GetSessionSummary(), "11", 0, 0, nil)
	if len(scopedAfter.PartyTeammates) != 1 {
		t.Fatalf("expected 1 party teammate in Ranked 11 scope, got %+v", scopedAfter.PartyTeammates)
	}
	pt := scopedAfter.PartyTeammates[0]
	if pt.GamesTogether != 2 || pt.Score != 800 || pt.AvgScore != 400.0 || pt.WinsTogether != 1 || pt.LossesTogether != 1 {
		t.Errorf("expected Ranked-only stats (2 games, 800 score, 1-1), got %+v", pt)
	}
}

func TestSessionMatchDetail_MapNameOvertimeAndFivesEventsFallback(t *testing.T) {
	ctx := context.Background()
	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "meta.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	// Seed match record with MapName and FivesEvents (no ReplayStatsJSON yet) to test metadata & FivesEvents fallback.
	if err := store.UpsertDiscoveredMatches(ctx, []*storage.MatchRecord{{
		MatchGUID:            "meta-guid-1",
		MapName:              "Park_P",
		Playlist:             11,
		RecordStartTimestamp: time.Now().UTC().Unix(),
	}}); err != nil {
		t.Fatalf("UpsertDiscoveredMatches: %v", err)
	}
	if _, err := store.SaveMatchFives(ctx, "meta-guid-1", &contracts.MatchFivesPayload{
		Players: []contracts.MatchPlayerFivesInput{
			{PlayerID: "Epic|friend_a|0", PlayerName: "FriendA", Team: 0, LowFives: 2, HighFives: 1},
		},
		Events: []contracts.FivesEvent{
			{Type: "low_five", TimestampSeconds: 30, Frame: 900, PlayerName: "FriendA", PlayerID: "Epic|friend_a|0", Team: 0},
			{Type: "low_five", TimestampSeconds: 80, Frame: 2400, PlayerName: "FriendA", PlayerID: "Epic|friend_a|0", Team: 0},
			{Type: "high_five", TimestampSeconds: 120, Frame: 3600, PlayerName: "FriendA", PlayerID: "Epic|friend_a|0", Team: 0},
		},
	}); err != nil {
		t.Fatalf("SaveMatchFives: %v", err)
	}

	tr := session.NewSessionTracker(session.WithStateStore(store))
	tr.SetLocalPlayerIDs([]string{"Steam|local_1|0"})

	// Conclude live overtime match -> Overtime captured immediately from CurrentMatchResponse.IsOvertime.
	tr.ConcludeMatch(partyTestMatch("meta-guid-1", 11, "victory", false, true, 0,
		[]playertrack.LobbyPlayer{
			{PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 0, Stats: playertrack.PlayerStatsSummary{Score: 410}},
		}, nil))

	s := tr.GetSessionSummary()
	if len(s.Matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(s.Matches))
	}
	m := s.Matches[0]
	if m.MapName != "Park_P" {
		t.Errorf("expected hydrated MapName=Park_P, got %q", m.MapName)
	}
	if !m.Overtime {
		t.Errorf("expected Overtime=true captured from live match")
	}
	var foundFriend bool
	for _, p := range m.Players {
		if p.PlayerID == "Epic|friend_a|0" {
			foundFriend = true
			if p.LowFives != 2 || p.HighFives != 1 {
				t.Errorf("expected FriendA fives hydrated to 2/1, got %d/%d", p.LowFives, p.HighFives)
			}
		}
	}
	if !foundFriend {
		t.Fatalf("expected FriendA in match players")
	}
}

func TestSessionTracker_LiveSSE_EmitsSessionUpdateOnlyOnPartyChange(t *testing.T) {
	tr := session.NewSessionTracker()
	tr.SetLocalPlayerIDs([]string{"Steam|local_1|0"})

	ch, cancel := tr.Subscribe()
	defer cancel()

	drain := func() []session.SessionEvent {
		var evs []session.SessionEvent
		for {
			select {
			case ev := <-ch:
				evs = append(evs, ev)
			default:
				return evs
			}
		}
	}

	// Match 1 active (first match of session): must emit ONLY EventMatchUpdate (no EventSessionUpdate).
	m1 := partyTestMatch("sse-g1", 11, "", true, false, 0,
		[]playertrack.LobbyPlayer{{PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 0}}, nil)
	tr.RecordActiveMatch(m1)
	evs := drain()
	if len(evs) != 1 || evs[0].Event != session.EventMatchUpdate {
		t.Fatalf("Match 1 start: expected [match_update], got %+v", evs)
	}

	// Conclude Match 1 -> emits match_ended + session_update.
	m1.ActiveMatch = false
	m1.MatchEnded = true
	m1.Result = "victory"
	w0 := 0
	m1.WinnerTeam = &w0
	tr.ConcludeMatch(m1)
	_ = drain()

	// Match 2 starts WITH FriendA -> MUST emit match_update AND session_update immediately!
	m2 := partyTestMatch("sse-g2", 11, "", true, false, 0,
		[]playertrack.LobbyPlayer{{PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 0}}, nil)
	tr.RecordActiveMatch(m2)
	evs = drain()
	if len(evs) != 2 || evs[0].Event != session.EventMatchUpdate || evs[1].Event != session.EventSessionUpdate {
		t.Fatalf("Match 2 party join: expected [match_update, session_update], got %d events: %+v", len(evs), evs)
	}
	sessPayload, ok := evs[1].Data.(*session.SessionResponse)
	if !ok || len(sessPayload.PartyTeammates) != 1 || !sessPayload.PartyTeammates[0].IsInCurrentMatch {
		t.Fatalf("expected live session_update to carry FriendA with IsInCurrentMatch=true, got %+v", evs[1].Data)
	}

	// 5 mid-game score ticks -> MUST emit ONLY match_update (ZERO extra session_update frames).
	for i := 1; i <= 5; i++ {
		m2Tick := partyTestMatch("sse-g2", 11, "", true, false, 0,
			[]playertrack.LobbyPlayer{{
				PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 0,
				Stats: playertrack.PlayerStatsSummary{Score: i * 100, Goals: i},
			}}, nil)
		tr.RecordActiveMatch(m2Tick)
		evs = drain()
		if len(evs) != 1 || evs[0].Event != session.EventMatchUpdate {
			t.Fatalf("tick %d: expected single match_update without session_update spam, got %+v", i, evs)
		}
	}

	// Async PsyNet rank arrives for FriendA -> MUST emit match_update + 1 session_update with hydrated rank!
	r := contracts.PlayerPlaylistRank{PlaylistID: 11, Tier: 15, Division: 1, MMR: 1360, RankName: "Champion III Division II", ShortRank: "C3 · Div II"}
	m2Rank := partyTestMatch("sse-g2", 11, "", true, false, 0,
		[]playertrack.LobbyPlayer{{
			PlayerID: "Epic|friend_a|0", Platform: "Epic", Name: "FriendA", TeamNum: 0,
			CurrentRank: &r,
			Ranks:       playertrack.PlayerRanksSnapshot{"11": r},
		}}, nil)
	tr.RecordActiveMatch(m2Rank)
	evs = drain()
	if len(evs) != 2 || evs[0].Event != session.EventMatchUpdate || evs[1].Event != session.EventSessionUpdate {
		t.Fatalf("rank arrival: expected [match_update, session_update], got %+v", evs)
	}
	rankedPayload, ok := evs[1].Data.(*session.SessionResponse)
	if !ok || len(rankedPayload.PartyTeammates) != 1 || rankedPayload.PartyTeammates[0].CurrentRank == nil || rankedPayload.PartyTeammates[0].CurrentRank.MMR != 1360 {
		t.Fatalf("expected hydrated rank 1360 in session_update, got %+v", evs[1].Data)
	}
}

func TestSessionResponse_LocalRanksFallbackDeepCloneAndFilter(t *testing.T) {
	ctx := context.Background()
	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "local_ranks.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	if err := store.UpsertPlayer(ctx, &storage.PlayerRecord{
		PlayerID:    "Steam|local_1|0",
		Platform:    "Steam",
		PlayerName:  "LocalHero",
		RanksJSON:   `{"11":{"playlist_id":11,"playlist_name":"Ranked Doubles (2v2)","tier":16,"division":2,"rank_name":"Grand Champion I Division III","short_rank":"GC1 · Div III","mmr":1512},"13":{"playlist_id":13,"playlist_name":"Ranked Standard (3v3)","tier":14,"division":1,"rank_name":"Champion II Division II","short_rank":"C2 · Div II","mmr":1260}}`,
		FirstSeenAt: time.Now().UTC(),
		LastSeenAt:  time.Now().UTC(),
	}); err != nil {
		t.Fatalf("UpsertPlayer local: %v", err)
	}

	tr := session.NewSessionTracker(session.WithStateStore(store))
	tr.SetLocalPlayerIDs([]string{"Steam|local_1|0"})
	tr.ConcludeMatch(partyTestMatch("lr-1", 11, "victory", false, false, 0, nil, nil))

	sum := tr.GetSessionSummary()
	if len(sum.LocalRanks) != 2 {
		t.Fatalf("expected 2 LocalRanks hydrated from SQLite, got %+v", sum.LocalRanks)
	}
	if sum.LocalRanks["11"].Tier != 16 || sum.LocalRanks["11"].MMR != 1512 || sum.LocalRanks["13"].MMR != 1260 {
		t.Fatalf("unexpected LocalRanks values: %+v", sum.LocalRanks)
	}

	// Verify DeepClone isolates LocalRanks from mutation.
	cloned := sum.DeepClone()
	cloned.LocalRanks["11"] = contracts.PlayerPlaylistRank{MMR: 9999}
	if sum.LocalRanks["11"].MMR == 9999 {
		t.Fatalf("DeepClone mutation leaked into SessionResponse.LocalRanks")
	}

	// Verify FilterSessionSummary preserves LocalRanks with and without store.
	filteredWithStore := session.FilterSessionSummary(sum, "11", 0, 0, store)
	if len(filteredWithStore.LocalRanks) != 2 || filteredWithStore.LocalRanks["11"].MMR != 1512 {
		t.Fatalf("FilterSessionSummary(store) lost LocalRanks: %+v", filteredWithStore.LocalRanks)
	}
	filteredNoStore := session.FilterSessionSummary(sum, "11", 0, 0, nil)
	if len(filteredNoStore.LocalRanks) != 2 || filteredNoStore.LocalRanks["11"].MMR != 1512 {
		t.Fatalf("FilterSessionSummary(nil store) lost LocalRanks: %+v", filteredNoStore.LocalRanks)
	}
	filteredNoStore.LocalRanks["11"] = contracts.PlayerPlaylistRank{MMR: 1}
	if sum.LocalRanks["11"].MMR != 1512 {
		t.Fatalf("FilterSessionSummary mutated original LocalRanks map")
	}

	// Verify mmr_history fallback when local player has no players.ranks_json row.
	store2, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "local_mmr_fallback.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore fallback: %v", err)
	}
	defer store2.Close()
	if err := store2.RecordMMR(ctx, &storage.MMRHistoryRecord{
		RecordedAt: time.Now().UTC(), PlaylistID: 11, MMR: 1495, Tier: 16, Division: 1,
	}); err != nil {
		t.Fatalf("RecordMMR: %v", err)
	}
	tr2 := session.NewSessionTracker(session.WithStateStore(store2))
	tr2.SetLocalPlayerIDs([]string{"Steam|local_mmr_only|0"})
	sum2 := tr2.GetSessionSummary()
	if len(sum2.LocalRanks) != 1 || sum2.LocalRanks["11"].MMR != 1495 || sum2.LocalRanks["11"].Tier != 16 {
		t.Fatalf("expected LocalRanks mmr_history fallback (1495 MMR, Tier 16), got %+v", sum2.LocalRanks)
	}
}
