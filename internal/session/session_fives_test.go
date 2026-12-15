package session

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/dank/rl-api-utils/internal/contracts"
	"github.com/dank/rl-api-utils/internal/playertrack"
	"github.com/dank/rl-api-utils/internal/storage"
)

func TestSessionSummary_HydratesFivesTotalsPerMatchAndPerPlayer(t *testing.T) {
	ctx := context.Background()
	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "sess_fives.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	tracker := NewSessionTracker(
		WithStateStore(store),
		WithClock(func() time.Time { return now }),
	)
	tracker.SetLocalPlayerIDs([]string{"Steam|76561198000000001|0"})

	localTeam := 1
	winnerTeam := 1
	tracker.ConcludeMatch(&playertrack.CurrentMatchResponse{
		MatchGUID:    "SESS-FIVES-1",
		PlaylistID:   11,
		PlaylistName: "Ranked Doubles (2v2)",
		LocalTeam:    &localTeam,
		WinnerTeam:   &winnerTeam,
		Result:       "victory",
		LocalPlayer: &playertrack.LobbyPlayer{
			PlayerID: "Steam|76561198000000001|0", Platform: "Steam", Name: "strmshdw", TeamNum: 1, IsLocal: true,
			Stats: playertrack.PlayerStatsSummary{Score: 500, Goals: 2},
		},
		Teammates: []playertrack.LobbyPlayer{
			{
				PlayerID: "Epic|xander-1|0", Platform: "Epic", Name: "XanderBrendon", TeamNum: 1,
				Stats: playertrack.PlayerStatsSummary{Score: 400, Assists: 2},
			},
		},
		Opponents: []playertrack.LobbyPlayer{
			{
				PlayerID: "PlayStation|opp-1|0", Platform: "PlayStation", Name: "RivalOne", TeamNum: 0,
				Stats: playertrack.PlayerStatsSummary{Score: 300, Goals: 1},
			},
		},
	})

	// Persist match + players + fives in storage (simulating post-match replay sync & extraction).
	if err := store.SyncReplayStats(ctx, &storage.ReplayMatchStats{
		MatchGUID:   "SESS-FIVES-1",
		MapName:     "FF_Dusk_P",
		Playlist:    11,
		BlueScore:   1,
		OrangeScore: 2,
		WinnerTeam:  &winnerTeam,
		Date:        now.Format(time.RFC3339),
		Players: []storage.ReplayPlayerStats{
			{Name: "strmshdw", Platform: "Steam", OnlineID: "76561198000000001", Team: 1, IsLocal: true, Score: 500, Goals: 2},
			{Name: "XanderBrendon", Platform: "Epic", OnlineID: "xander-1", Team: 1, Score: 400, Assists: 2},
			{Name: "RivalOne", Platform: "PlayStation", OnlineID: "opp-1", Team: 0, Score: 300, Goals: 1},
		},
	}); err != nil {
		t.Fatalf("SyncReplayStats: %v", err)
	}

	if _, err := store.SaveMatchFives(ctx, "SESS-FIVES-1", &contracts.MatchFivesPayload{
		Players: []contracts.MatchPlayerFivesInput{
			{PlayerID: "Steam|76561198000000001|0", PlayerName: "strmshdw", Team: 1, LowFives: 0, HighFives: 1},
			{PlayerID: "Epic|xander-1|0", PlayerName: "XanderBrendon", Team: 1, LowFives: 2, HighFives: 0},
			{PlayerID: "PlayStation|opp-1|0", PlayerName: "RivalOne", Team: 0, LowFives: 1, HighFives: 0},
		},
		Events: []contracts.FivesEvent{
			{Type: "low_five", TimestampSeconds: 76.1, Frame: 1220, PlayerName: "XanderBrendon", Team: 1},
			{Type: "high_five", TimestampSeconds: 180.0, Frame: 3000, PlayerName: "strmshdw", Team: 1},
		},
	}); err != nil {
		t.Fatalf("SaveMatchFives: %v", err)
	}

	// Active session summary must hydrate totals, per-match, per-player, and for/against splits.
	sum := tracker.GetSessionSummary()
	if sum.TotalLowFives != 3 || sum.TotalHighFives != 1 {
		t.Fatalf("expected session totals LF=3 HF=1, got LF=%d HF=%d", sum.TotalLowFives, sum.TotalHighFives)
	}
	if sum.ForStats == nil || sum.ForStats.TotalHighFives != 1 || sum.ForStats.TotalLowFives != 0 {
		t.Fatalf("unexpected ForStats fives: %+v", sum.ForStats)
	}
	if sum.AgainstStats == nil || sum.AgainstStats.TotalLowFives != 1 || sum.AgainstStats.TotalHighFives != 0 {
		t.Fatalf("unexpected AgainstStats fives: %+v", sum.AgainstStats)
	}
	if len(sum.Matches) != 1 || !sum.Matches[0].FivesParsed || sum.Matches[0].LowFives != 3 || sum.Matches[0].HighFives != 1 || len(sum.Matches[0].FivesEvents) != 2 {
		t.Fatalf("unexpected SessionMatchDetail fives: %+v", sum.Matches)
	}

	foundXander := false
	for _, p := range sum.Matches[0].Players {
		if p.Name == "XanderBrendon" {
			foundXander = true
			if p.LowFives != 2 {
				t.Fatalf("expected XanderBrendon LowFives=2 on SessionMatchPlayer, got %+v", p)
			}
		}
	}
	if !foundXander {
		t.Fatal("XanderBrendon missing from session match players")
	}

	// Historical session lookup + playlist filter must also preserve fives totals.
	sessionID := sum.SessionID
	tracker.Reset()
	hist, err := tracker.GetHistoricalSession(ctx, sessionID)
	if err != nil {
		t.Fatalf("GetHistoricalSession: %v", err)
	}
	if hist.TotalLowFives != 3 || hist.TotalHighFives != 1 {
		t.Fatalf("historical session fives mismatch: LF=%d HF=%d", hist.TotalLowFives, hist.TotalHighFives)
	}

	filtered := FilterSessionSummary(hist, "2v2", 0, 0, store)
	if filtered.TotalLowFives != 3 || filtered.TotalHighFives != 1 {
		t.Fatalf("filtered session fives mismatch: LF=%d HF=%d", filtered.TotalLowFives, filtered.TotalHighFives)
	}
}

func TestSessionTracker_AttachMatchFives_PreservesBoxStatsAndExistingTelemetry(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	tracker := NewSessionTracker(WithClock(func() time.Time { return now }))
	tracker.SetLocalPlayerIDs([]string{"Steam|76561198000000001|0"})

	if tracker.AttachMatchFives("", &contracts.MatchFivesPayload{}) {
		t.Fatal("expected false for empty guid")
	}
	if tracker.AttachMatchFives("NO-SUCH-GUID", &contracts.MatchFivesPayload{}) {
		t.Fatal("expected false for unknown guid")
	}
	if tracker.AttachMatchFives("SESS-ONLY-1", nil) {
		t.Fatal("expected false for nil payload")
	}

	lt, wt := 1, 1
	tracker.ConcludeMatch(&playertrack.CurrentMatchResponse{
		MatchGUID:    "SESS-ONLY-1",
		PlaylistID:   11,
		PlaylistName: "Ranked Doubles (2v2)",
		LocalTeam:    &lt,
		WinnerTeam:   &wt,
		Result:       "victory",
		LocalPlayer: &playertrack.LobbyPlayer{
			PlayerID: "Steam|76561198000000001|0", Platform: "Steam", Name: "strmshdw", TeamNum: 1, IsLocal: true,
			Stats: playertrack.PlayerStatsSummary{Score: 620, Goals: 3, Assists: 1, Saves: 2, Shots: 6, Demos: 2},
		},
		Teammates: []playertrack.LobbyPlayer{
			{
				PlayerID: "Epic|xander-1|0", Platform: "Epic", Name: "XanderBrendon", TeamNum: 1,
				Stats: playertrack.PlayerStatsSummary{Score: 410, Goals: 1, Assists: 2, Saves: 1, Shots: 4, Demos: 1},
			},
		},
		Opponents: []playertrack.LobbyPlayer{
			{
				PlayerID: "PlayStation|opp-1|0", Platform: "PlayStation", Name: "RivalOne", TeamNum: 0,
				Stats: playertrack.PlayerStatsSummary{Score: 350, Goals: 2, Assists: 1, Saves: 3, Shots: 5, Demos: 1},
			},
		},
	})

	payload := &contracts.MatchFivesPayload{
		Players: []contracts.MatchPlayerFivesInput{
			{PlayerName: "strmshdw", Team: 1, LowFives: 1, HighFives: 1},
			{PlayerName: "XanderBrendon", Team: 1, LowFives: 2, HighFives: 0},
			{PlayerName: "RivalOne", Team: 0, LowFives: 1, HighFives: 0},
		},
		Events: []contracts.FivesEvent{
			{Type: "low_five", TimestampSeconds: 76.1, Frame: 1220, PlayerName: "XanderBrendon", Team: 1},
			{Type: "low_five", TimestampSeconds: 211.1, Frame: 3685, PlayerName: "XanderBrendon", Team: 1},
			{Type: "high_five", TimestampSeconds: 180.0, Frame: 3000, PlayerName: "strmshdw", Team: 1},
		},
	}
	if !tracker.AttachMatchFives("SESS-ONLY-1", payload) {
		t.Fatal("expected AttachMatchFives to return true for session-only match")
	}
	// Call twice to verify idempotency.
	if !tracker.AttachMatchFives("SESS-ONLY-1", payload) {
		t.Fatal("expected second AttachMatchFives to return true")
	}

	sum := tracker.GetSessionSummary()
	if sum.TotalLowFives != 4 || sum.TotalHighFives != 1 {
		t.Fatalf("expected session LF=4 HF=1, got LF=%d HF=%d", sum.TotalLowFives, sum.TotalHighFives)
	}
	if sum.ForStats == nil ||
		sum.ForStats.TotalScore != 620 || sum.ForStats.TotalGoals != 3 ||
		sum.ForStats.TotalAssists != 1 || sum.ForStats.TotalSaves != 2 ||
		sum.ForStats.TotalShots != 6 || sum.ForStats.TotalDemosInflicted != 2 ||
		sum.ForStats.TotalLowFives != 1 || sum.ForStats.TotalHighFives != 1 {
		t.Fatalf("ForStats box stats corrupted or fives missing: %+v", sum.ForStats)
	}
	if sum.AgainstStats == nil ||
		sum.AgainstStats.TotalScore != 350 || sum.AgainstStats.TotalGoals != 2 ||
		sum.AgainstStats.TotalAssists != 1 || sum.AgainstStats.TotalSaves != 3 ||
		sum.AgainstStats.TotalShots != 5 || sum.AgainstStats.TotalDemosInflicted != 1 ||
		sum.AgainstStats.TotalLowFives != 1 || sum.AgainstStats.TotalHighFives != 0 {
		t.Fatalf("AgainstStats box stats corrupted or fives missing: %+v", sum.AgainstStats)
	}
	if len(sum.Matches) != 1 || !sum.Matches[0].FivesParsed || len(sum.Matches[0].FivesEvents) != 3 {
		t.Fatalf("unexpected match fives metadata: %+v", sum.Matches)
	}
	if sum.Matches[0].FivesEvents[0].PlayerID != "Epic|xander-1|0" {
		t.Fatalf("expected canonical PlayerID enriched on session FivesEvent, got %q", sum.Matches[0].FivesEvents[0].PlayerID)
	}

	// Second match with existing replayTelemetry (Ballchasing BPM & box stats): AttachMatchFives must merge ONLY fives.
	tracker.ConcludeMatch(&playertrack.CurrentMatchResponse{
		MatchGUID:  "SESS-TEL-2",
		PlaylistID: 11,
		LocalTeam:  &lt,
		WinnerTeam: &wt,
		Result:     "victory",
	})
	tracker.AttachReplayTelemetry("SESS-TEL-2", &storage.ReplayMatchStats{
		MatchGUID:  "SESS-TEL-2",
		Playlist:   11,
		WinnerTeam: &wt,
		Players: []storage.ReplayPlayerStats{
			{
				Name: "strmshdw", Platform: "Steam", OnlineID: "76561198000000001", Team: 1, IsLocal: true,
				Score: 700, Goals: 4, Assists: 0, Saves: 2, Shots: 6, Demos: 1,
			},
			{
				Name: "RivalTwo", Platform: "Epic", OnlineID: "opp-2", Team: 0,
				Score: 280, Goals: 1, Assists: 0, Saves: 1, Shots: 3, Demos: 0,
			},
		},
	})
	if !tracker.AttachMatchFives("SESS-TEL-2", &contracts.MatchFivesPayload{
		Players: []contracts.MatchPlayerFivesInput{
			{PlayerID: "76561198000000001", PlayerName: "strmshdw", Team: 1, LowFives: 0, HighFives: 2},
		},
		Events: []contracts.FivesEvent{
			{Type: "high_five", TimestampSeconds: 90, Frame: 1500, PlayerName: "strmshdw", Team: 1},
			{Type: "high_five", TimestampSeconds: 150, Frame: 2500, PlayerName: "strmshdw", Team: 1},
		},
	}) {
		t.Fatal("expected AttachMatchFives to merge into existing replayTelemetry")
	}

	sum2 := tracker.GetSessionSummary()
	if sum2.ForStats.TotalScore != 1320 || sum2.ForStats.TotalGoals != 7 || sum2.ForStats.TotalHighFives != 3 {
		t.Fatalf("expected merged telemetry + fives (score=1320, goals=7, HF=3), got %+v", sum2.ForStats)
	}
	if sum2.AgainstStats.TotalScore != 630 || sum2.AgainstStats.TotalGoals != 3 {
		t.Fatalf("expected AgainstStats score=630 goals=3 preserved, got %+v", sum2.AgainstStats)
	}
}
