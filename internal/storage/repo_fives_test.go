package storage

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/dank/rl-api-utils/internal/contracts"
	"github.com/dank/rl-api-utils/internal/domain"
)

func seedFivesTestMatch(t *testing.T, store StateStore, guid string, ts int64) {
	t.Helper()
	ctx := context.Background()
	w := 1
	stats := &ReplayMatchStats{
		MatchGUID:   guid,
		MapName:     "FF_Dusk_P",
		Playlist:    11,
		BlueScore:   4,
		OrangeScore: 5,
		WinnerTeam:  &w,
		Date:        time.Unix(ts, 0).UTC().Format(time.RFC3339),
		Players: []ReplayPlayerStats{
			{
				Name: "strmshdw", Platform: "Steam", OnlineID: "76561198000000001", Team: 1,
				IsLocal: true, Score: 671, Goals: 4, Assists: 0, Saves: 1, Shots: 5,
				Core: &domain.CoreStats{Score: 671, Goals: 4, Saves: 1, Shots: 5},
			},
			{
				Name: "XanderBrendon", Platform: "Epic", OnlineID: "epic-xander-1", Team: 1,
				Score: 395, Goals: 0, Assists: 3, Saves: 0, Shots: 3,
				Core: &domain.CoreStats{Score: 395, Assists: 3, Shots: 3},
			},
			{
				Name: "Lucid_Network", Platform: "PlayStation", OnlineID: "psn-lucid-1", Team: 0,
				Score: 773, Goals: 4, Assists: 0, Saves: 2, Shots: 5,
				Core: &domain.CoreStats{Score: 773, Goals: 4, Saves: 2, Shots: 5},
			},
		},
	}
	if err := store.SyncReplayStats(ctx, stats); err != nil {
		t.Fatalf("SyncReplayStats: %v", err)
	}
}

func TestSaveMatchFives_IdempotencyPreservationAndAggregation(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "fives.db")
	store, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	seedFivesTestMatch(t, store, "MATCH-FIVES-1", 1765400000)
	seedFivesTestMatch(t, store, "MATCH-FIVES-2", 1765403600)

	payload := &contracts.MatchFivesPayload{
		Players: []contracts.MatchPlayerFivesInput{
			{PlayerID: "76561198000000001", PlayerName: "strmshdw", Team: 1, LowFives: 0, HighFives: 1},
			{PlayerName: "XanderBrendon", Team: 1, LowFives: 2, HighFives: 0},
			{PlayerID: "psn-lucid-1", PlayerName: "Lucid_Network", Team: 0, LowFives: 1, HighFives: 0},
		},
		Events: []contracts.FivesEvent{
			{Type: "low_five", TimestampSeconds: 211.096, Frame: 3685, PlayerName: "XanderBrendon", Team: 1},
			{Type: "low_five", TimestampSeconds: 76.105, Frame: 1220, PlayerName: "XanderBrendon", Team: 1},
			{Type: "low_five", TimestampSeconds: 76.105, Frame: 1220, PlayerName: "XanderBrendon", Team: 1}, // dup
			{Type: "high_five", TimestampSeconds: 180.5, Frame: 2900, PlayerName: "strmshdw", Team: 1},
		},
	}

	res, err := store.SaveMatchFives(ctx, "MATCH-FIVES-1", payload)
	if err != nil {
		t.Fatalf("SaveMatchFives: %v", err)
	}
	if res.LowFives != 3 || res.HighFives != 1 || !res.FivesParsed || res.PlayersUpdated != 3 {
		t.Fatalf("unexpected SaveMatchFives result: %+v", res)
	}
	if len(res.FivesEvents) != 3 || res.FivesEvents[0].Frame != 1220 || res.FivesEvents[0].PlayerID != "Epic|epic-xander-1|0" {
		t.Fatalf("unexpected normalized events: %+v", res.FivesEvents)
	}

	// Re-posting identical payload must remain idempotent (zero double counting).
	res2, err := store.SaveMatchFives(ctx, "MATCH-FIVES-1", payload)
	if err != nil {
		t.Fatalf("second SaveMatchFives: %v", err)
	}
	if res2.LowFives != 3 || res2.HighFives != 1 {
		t.Fatalf("idempotency violated: %+v", res2)
	}

	// Subsequent Ballchasing SyncReplayStats + SaveMatchPlayers must NEVER overwrite persisted fives!
	seedFivesTestMatch(t, store, "MATCH-FIVES-1", 1765400000)

	matches, total, err := store.ListHistoricalMatches(ctx, MatchFilter{Limit: 10})
	if err != nil || total != 2 {
		t.Fatalf("ListHistoricalMatches err=%v total=%d", err, total)
	}
	var m1 *HistoricalMatchRecord
	for _, m := range matches {
		if m.MatchGUID == "MATCH-FIVES-1" {
			m1 = m
		}
	}
	if m1 == nil || m1.LowFives != 3 || m1.HighFives != 1 || !m1.FivesParsed || len(m1.FivesEvents) != 3 {
		t.Fatalf("fives lost or not hydrated on HistoricalMatchRecord: %+v", m1)
	}
	if m1.Stats == nil || m1.Stats.LowFives != 3 || m1.Stats.HighFives != 1 || !m1.Stats.FivesParsed {
		t.Fatalf("fives not mirrored on ReplayMatchStats: %+v", m1.Stats)
	}
	foundXander := false
	for _, p := range m1.Stats.Players {
		if p.Name == "XanderBrendon" {
			foundXander = true
			if p.LowFives != 2 || p.HighFives != 0 || p.Core == nil || p.Core.LowFives != 2 {
				t.Fatalf("XanderBrendon player/CoreStats fives mismatch: %+v core=%+v", p, p.Core)
			}
		}
	}
	if !foundXander {
		t.Fatal("XanderBrendon missing from enriched match players")
	}

	// Verify player directory aggregation + sort=fives.
	summaries, _, err := store.FilterPlayerSummaries(ctx, PlayerDirectoryFilter{
		Role: "all", Sort: "fives", Order: "desc", Limit: 10,
	})
	if err != nil {
		t.Fatalf("FilterPlayerSummaries: %v", err)
	}
	if len(summaries) < 2 {
		t.Fatalf("expected >= 2 non-local players, got %d", len(summaries))
	}
	if summaries[0].PlayerName != "XanderBrendon" || summaries[0].TotalLowFives != 2 || summaries[0].TotalHighFives != 0 {
		t.Fatalf("expected XanderBrendon ranked #1 by fives (2 LF), got %+v", summaries[0])
	}
	if summaries[1].PlayerName != "Lucid_Network" || summaries[1].TotalLowFives != 1 {
		t.Fatalf("expected Lucid_Network ranked #2 by fives (1 LF), got %+v", summaries[1])
	}

	// Verify ListPlayerMatches carries per-match & per-player fives + sort_by=low_fives.
	pmList, _, err := store.ListPlayerMatches(ctx, "Epic|epic-xander-1|0", PlayerMatchFilter{
		SortBy: "low_fives", SortDir: "desc", Limit: 10,
	})
	if err != nil || len(pmList) != 2 {
		t.Fatalf("ListPlayerMatches err=%v len=%d", err, len(pmList))
	}
	if pmList[0].MatchGUID != "MATCH-FIVES-1" || pmList[0].PlayerStats.LowFives != 2 || pmList[0].LowFives != 3 {
		t.Fatalf("unexpected sorted player match detail: %+v", pmList[0])
	}

	// Verify local player split stats aggregate high_fives.
	withSt, _ := store.ComputePlayerSplitStats(ctx, "me", "strmshdw", nil, 0, 0, 0, 0, 0, 0)
	if withSt.TotalHighFives != 1 || withSt.TotalLowFives != 0 {
		t.Fatalf("expected local player TotalHighFives=1, got %+v", withSt)
	}
}

func TestListMatchesPendingFivesAndParseError(t *testing.T) {
	ctx := context.Background()
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "pending.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	if err := store.UpsertDiscoveredMatches(ctx, []*MatchRecord{
		{MatchGUID: "G-1", RecordStartTimestamp: 100, LocalFilePath: "/tmp/a.replay", DownloadStatus: DownloadDownloaded},
		{MatchGUID: "G-2", RecordStartTimestamp: 200, LocalFilePath: "/tmp/b.replay", DownloadStatus: DownloadDownloaded},
	}); err != nil {
		t.Fatalf("UpsertDiscoveredMatches: %v", err)
	}

	pending, err := store.ListMatchesPendingFives(ctx, 10)
	if err != nil || len(pending) != 2 || pending[0].MatchGUID != "G-2" {
		t.Fatalf("unexpected pending list (newest-first): err=%v len=%d first=%+v", err, len(pending), pending)
	}

	if err := store.MarkMatchFivesParseError(ctx, "G-2"); err != nil {
		t.Fatalf("MarkMatchFivesParseError: %v", err)
	}
	rec, err := store.GetMatch(ctx, "G-2")
	if err != nil || rec.FivesParsed || !rec.FivesParseFailed {
		t.Fatalf("expected FivesParsed=false, FivesParseFailed=true, got %+v err=%v", rec, err)
	}
	pending, err = store.ListMatchesPendingFives(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0].MatchGUID != "G-1" {
		t.Fatalf("expected G-2 excluded after parse error, got %+v", pending)
	}

	// Viewer push-back can still upgrade a parse-error match to parsed=true!
	if _, err := store.SaveMatchFives(ctx, "G-2", &contracts.MatchFivesPayload{}); err != nil {
		t.Fatalf("SaveMatchFives upgrade failed: %v", err)
	}
	rec, _ = store.GetMatch(ctx, "G-2")
	if !rec.FivesParsed || rec.FivesParseFailed {
		t.Fatalf("expected G-2 upgraded to FivesParsed=true, got %+v", rec)
	}
}

func TestJSONStore_FivesRoundTrip(t *testing.T) {
	ctx := context.Background()
	jsonPath := filepath.Join(t.TempDir(), "state.json")
	store, err := NewJSONStore(jsonPath)
	if err != nil {
		t.Fatalf("NewJSONStore: %v", err)
	}
	seedFivesTestMatch(t, store, "JSON-M1", 1765400000)
	if _, err := store.SaveMatchFives(ctx, "JSON-M1", &contracts.MatchFivesPayload{
		Players: []contracts.MatchPlayerFivesInput{
			{PlayerName: "XanderBrendon", Team: 1, LowFives: 2, HighFives: 1},
		},
		Events: []contracts.FivesEvent{
			{Type: "low_five", TimestampSeconds: 50.0, Frame: 1500, PlayerName: "XanderBrendon", Team: 1},
		},
	}); err != nil {
		t.Fatalf("JSONStore SaveMatchFives: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	reopened, err := NewJSONStore(jsonPath)
	if err != nil {
		t.Fatalf("reopen NewJSONStore: %v", err)
	}
	defer reopened.Close()

	m, err := reopened.GetMatch(ctx, "JSON-M1")
	if err != nil || m.LowFives != 2 || m.HighFives != 1 || !m.FivesParsed || len(m.FivesEvents) != 1 {
		t.Fatalf("JSONStore reload mismatch: %+v err=%v", m, err)
	}
	mps, err := reopened.GetMatchPlayers(ctx, "JSON-M1")
	if err != nil {
		t.Fatalf("GetMatchPlayers: %v", err)
	}
	found := false
	for _, mp := range mps {
		if mp.PlayerName == "XanderBrendon" {
			found = true
			if mp.LowFives != 2 || mp.HighFives != 1 {
				t.Fatalf("JSONStore match_players fives lost: %+v", mp)
			}
		}
	}
	if !found {
		t.Fatal("XanderBrendon missing after JSONStore reload")
	}
}

func TestLegacySQLiteMigrationAddsFivesColumns(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy.db")

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	_, err = rawDB.ExecContext(ctx, `
		CREATE TABLE matches (
			match_guid TEXT PRIMARY KEY,
			record_start_timestamp INTEGER NOT NULL,
			map_name TEXT NOT NULL DEFAULT '',
			playlist INTEGER NOT NULL DEFAULT 0,
			replay_url TEXT NOT NULL DEFAULT '',
			download_status TEXT NOT NULL DEFAULT 'PENDING',
			local_file_path TEXT NOT NULL DEFAULT '',
			downloaded_at INTEGER,
			upload_status TEXT NOT NULL DEFAULT 'PENDING',
			ballchasing_id TEXT NOT NULL DEFAULT '',
			ballchasing_url TEXT NOT NULL DEFAULT '',
			uploaded_at INTEGER,
			retry_count INTEGER NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		);
		CREATE TABLE match_players (
			match_guid TEXT NOT NULL,
			player_id TEXT NOT NULL,
			team_num INTEGER NOT NULL,
			is_local INTEGER NOT NULL DEFAULT 0,
			won INTEGER,
			score INTEGER NOT NULL DEFAULT 0,
			goals INTEGER NOT NULL DEFAULT 0,
			assists INTEGER NOT NULL DEFAULT 0,
			saves INTEGER NOT NULL DEFAULT 0,
			shots INTEGER NOT NULL DEFAULT 0,
			demos INTEGER NOT NULL DEFAULT 0,
			car_name TEXT NOT NULL DEFAULT '',
			stats_json TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (match_guid, player_id)
		);
		INSERT INTO matches (match_guid, record_start_timestamp, created_at, updated_at) VALUES ('OLD-1', 1000, 1000, 1000);
		INSERT INTO match_players (match_guid, player_id, team_num) VALUES ('OLD-1', 'Epic|p1|0', 0);
	`)
	_ = rawDB.Close()
	if err != nil {
		t.Fatalf("seed legacy schema: %v", err)
	}

	store, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore migration failed: %v", err)
	}
	defer store.Close()

	if _, err := store.SaveMatchFives(ctx, "OLD-1", &contracts.MatchFivesPayload{
		Players: []contracts.MatchPlayerFivesInput{{PlayerID: "Epic|p1|0", Team: 0, LowFives: 1}},
	}); err != nil {
		t.Fatalf("SaveMatchFives after migration failed: %v", err)
	}

	if _, err := store.SaveMatchFives(ctx, "MISSING", &contracts.MatchFivesPayload{}); !errors.Is(err, ErrMatchNotFound) {
		t.Fatalf("expected ErrMatchNotFound, got %v", err)
	}
	if _, err := store.SaveMatchFives(ctx, "OLD-1", &contracts.MatchFivesPayload{
		Players: []contracts.MatchPlayerFivesInput{{PlayerName: "bad", LowFives: -1}},
	}); !errors.Is(err, ErrInvalidFivesPayload) {
		t.Fatalf("expected ErrInvalidFivesPayload for negative count, got %v", err)
	}
}

func TestSyncReplayStats_ProjectsPreExistingFivesOntoMatchPlayers(t *testing.T) {
	ctx := context.Background()

	runScenario := func(t *testing.T, name string, openStore func() (StateStore, func() StateStore)) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			store, reopen := openStore()
			fivesStore, ok := store.(MatchFivesStore)
			if !ok {
				t.Fatalf("store does not implement MatchFivesStore")
			}

			// 1. Discover match with 0 match_players rows (offline/replay-first sync).
			if err := store.UpsertDiscoveredMatches(ctx, []*MatchRecord{{
				MatchGUID:            "REPLAY-FIRST-1",
				RecordStartTimestamp: 1765500000,
				MapName:              "DFHStadium_P",
				Playlist:             11,
				DownloadStatus:       DownloadDownloaded,
			}}); err != nil {
				t.Fatalf("UpsertDiscoveredMatches: %v", err)
			}

			// 2. SaveMatchFives runs BEFORE match_players exist -> players_updated=0, fives_parsed=1.
			res, err := fivesStore.SaveMatchFives(ctx, "REPLAY-FIRST-1", &contracts.MatchFivesPayload{
				Players: []contracts.MatchPlayerFivesInput{
					{PlayerName: "XanderBrendon", Team: 1, LowFives: 2, HighFives: 0},
					{PlayerName: "strmshdw", Team: 1, LowFives: 0, HighFives: 1},
					{PlayerName: "Lucid_Network", Team: 0, LowFives: 1, HighFives: 0},
				},
				Events: []contracts.FivesEvent{
					{Type: "low_five", TimestampSeconds: 76.1, Frame: 1220, PlayerName: "XanderBrendon", Team: 1},
					{Type: "low_five", TimestampSeconds: 211.1, Frame: 3685, PlayerName: "XanderBrendon", Team: 1},
					{Type: "high_five", TimestampSeconds: 155.0, Frame: 2500, PlayerName: "strmshdw", Team: 1},
					{Type: "low_five", TimestampSeconds: 190.5, Frame: 3100, PlayerName: "Lucid_Network", Team: 0},
				},
			})
			if err != nil {
				t.Fatalf("SaveMatchFives: %v", err)
			}
			if res.PlayersUpdated != 0 || !res.FivesParsed || res.LowFives != 3 || res.HighFives != 1 {
				t.Fatalf("unexpected pre-player SaveMatchFives result: %+v", res)
			}

			// 3. Later SyncReplayStats inserts match_players (local player intentionally has nil Core/telemetry to test replay_stats_json name fallback).
			w := 1
			if err := store.SyncReplayStats(ctx, &ReplayMatchStats{
				MatchGUID:   "REPLAY-FIRST-1",
				MapName:     "DFHStadium_P",
				Playlist:    11,
				BlueScore:   2,
				OrangeScore: 4,
				WinnerTeam:  &w,
				Date:        time.Unix(1765500000, 0).UTC().Format(time.RFC3339),
				Players: []ReplayPlayerStats{
					{
						Name: "strmshdw", Platform: "Steam", OnlineID: "76561198000000001", Team: 1,
						IsLocal: true, Score: 640, Goals: 3, Assists: 1, Saves: 2, Shots: 5,
					},
					{
						Name: "XanderBrendon", Platform: "Epic", OnlineID: "epic-xander-1", Team: 1,
						Score: 420, Goals: 1, Assists: 2, Saves: 1, Shots: 3,
						Core: &domain.CoreStats{Score: 420, Goals: 1, Assists: 2, Saves: 1, Shots: 3},
					},
					{
						Name: "Lucid_Network", Platform: "PlayStation", OnlineID: "psn-lucid-1", Team: 0,
						Score: 510, Goals: 2, Assists: 0, Saves: 3, Shots: 4,
						Core: &domain.CoreStats{Score: 510, Goals: 2, Saves: 3, Shots: 4},
					},
				},
			}); err != nil {
				t.Fatalf("SyncReplayStats: %v", err)
			}

			if reopen != nil {
				store = reopen()
			}
			defer store.Close()

			// 4. Verify GetMatch shows totals AND canonical enriched PlayerIDs in FivesEvents.
			m, err := store.GetMatch(ctx, "REPLAY-FIRST-1")
			if err != nil {
				t.Fatalf("GetMatch: %v", err)
			}
			if !m.FivesParsed || m.LowFives != 3 || m.HighFives != 1 || len(m.FivesEvents) != 4 {
				t.Fatalf("GetMatch fives mismatch: %+v", m)
			}
			evIDByName := make(map[string]string, len(m.FivesEvents))
			for _, ev := range m.FivesEvents {
				evIDByName[ev.PlayerName] = ev.PlayerID
			}
			if evIDByName["XanderBrendon"] != "Epic|epic-xander-1|0" {
				t.Fatalf("expected XanderBrendon event enriched with canonical player_id, got %q", evIDByName["XanderBrendon"])
			}
			if evIDByName["strmshdw"] != "Steam|76561198000000001|0" {
				t.Fatalf("expected strmshdw event enriched with canonical player_id, got %q", evIDByName["strmshdw"])
			}
			if evIDByName["Lucid_Network"] != "PlayStation|psn-lucid-1|0" {
				t.Fatalf("expected Lucid_Network event enriched with canonical player_id, got %q", evIDByName["Lucid_Network"])
			}

			// 5. Verify GetMatchPlayers & enriched ListHistoricalMatches show exact per-player fives.
			mps, err := store.GetMatchPlayers(ctx, "REPLAY-FIRST-1")
			if err != nil || len(mps) != 3 {
				t.Fatalf("GetMatchPlayers err=%v len=%d", err, len(mps))
			}
			mpByID := make(map[string]*MatchPlayerRecord, len(mps))
			for _, mp := range mps {
				mpByID[mp.PlayerID] = mp
			}
			if mpByID["Epic|epic-xander-1|0"] == nil || mpByID["Epic|epic-xander-1|0"].LowFives != 2 || mpByID["Epic|epic-xander-1|0"].HighFives != 0 {
				t.Fatalf("XanderBrendon match_players fives mismatch: %+v", mpByID["Epic|epic-xander-1|0"])
			}
			if mpByID["Steam|76561198000000001|0"] == nil || mpByID["Steam|76561198000000001|0"].HighFives != 1 || mpByID["Steam|76561198000000001|0"].LowFives != 0 {
				t.Fatalf("strmshdw match_players fives mismatch: %+v", mpByID["Steam|76561198000000001|0"])
			}
			if mpByID["PlayStation|psn-lucid-1|0"] == nil || mpByID["PlayStation|psn-lucid-1|0"].LowFives != 1 || mpByID["PlayStation|psn-lucid-1|0"].HighFives != 0 {
				t.Fatalf("Lucid_Network match_players fives mismatch: %+v", mpByID["PlayStation|psn-lucid-1|0"])
			}

			// 6. Verify ListPlayers, ListPlayerSummaries / FilterPlayerSummaries, and GetPlayer + ListPlayerMatches.
			listedPlayers, err := store.ListPlayers(ctx, 10, 0)
			if err != nil || len(listedPlayers) != 2 {
				t.Fatalf("ListPlayers err=%v len=%d", err, len(listedPlayers))
			}
			xanderRec, err := store.GetPlayer(ctx, "Epic|epic-xander-1|0")
			if err != nil || xanderRec.PlayerName != "XanderBrendon" {
				t.Fatalf("GetPlayer XanderBrendon failed: rec=%+v err=%v", xanderRec, err)
			}

			summaries, _, err := store.FilterPlayerSummaries(ctx, PlayerDirectoryFilter{Role: "all", Sort: "fives", Order: "desc", Limit: 10})
			if err != nil || len(summaries) != 2 {
				t.Fatalf("FilterPlayerSummaries err=%v len=%d", err, len(summaries))
			}
			if summaries[0].PlayerName != "XanderBrendon" || summaries[0].TotalLowFives != 2 || summaries[0].TotalHighFives != 0 {
				t.Fatalf("expected XanderBrendon #1 with 2 LF, got %+v", summaries[0])
			}
			if summaries[1].PlayerName != "Lucid_Network" || summaries[1].TotalLowFives != 1 || summaries[1].TotalHighFives != 0 {
				t.Fatalf("expected Lucid_Network #2 with 1 LF, got %+v", summaries[1])
			}

			pmDetails, totalPM, err := store.ListPlayerMatches(ctx, "Epic|epic-xander-1|0", PlayerMatchFilter{Limit: 10})
			if err != nil || totalPM != 1 || pmDetails[0].PlayerStats.LowFives != 2 || pmDetails[0].PlayerStats.HighFives != 0 {
				t.Fatalf("ListPlayerMatches XanderBrendon fives mismatch: err=%v total=%d details=%+v", err, totalPM, pmDetails)
			}

			if splitProvider, ok := store.(interface {
				ComputePlayerSplitStats(ctx context.Context, playerID, playerName string, playlistIDs []int, fromUnix, toUnix int64, fbTMWins, fbTMLosses, fbOppWins, fbOppLosses int) (*PlayerRoleStatsSummary, *PlayerRoleStatsSummary)
			}); ok {
				withSt, _ := splitProvider.ComputePlayerSplitStats(ctx, "Steam|76561198000000001|0", "strmshdw", nil, 0, 0, 0, 0, 0, 0)
				if withSt.TotalHighFives != 1 || withSt.TotalLowFives != 0 {
					t.Fatalf("expected local player ComputePlayerSplitStats HF=1 LF=0, got %+v", withSt)
				}
			}
		})
	}

	runScenario(t, "SQLiteStore", func() (StateStore, func() StateStore) {
		st, err := NewSQLiteStore(filepath.Join(t.TempDir(), "replay_first.db"))
		if err != nil {
			t.Fatalf("NewSQLiteStore: %v", err)
		}
		return st, nil
	})

	runScenario(t, "JSONStore", func() (StateStore, func() StateStore) {
		jsonPath := filepath.Join(t.TempDir(), "replay_first.json")
		st, err := NewJSONStore(jsonPath)
		if err != nil {
			t.Fatalf("NewJSONStore: %v", err)
		}
		return st, func() StateStore {
			if err := st.Close(); err != nil {
				t.Fatalf("JSONStore Close: %v", err)
			}
			reopened, err := NewJSONStore(jsonPath)
			if err != nil {
				t.Fatalf("reopen NewJSONStore: %v", err)
			}
			return reopened
		}
	})
}

func TestListHistoricalMatches_SortByFives(t *testing.T) {
	ctx := context.Background()
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "sort_fives.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	seedFivesTestMatch(t, store, "M-NONE", 1765400100)
	seedFivesTestMatch(t, store, "M-HIGH", 1765400200)
	seedFivesTestMatch(t, store, "M-LOWS", 1765400300)

	if _, err := store.SaveMatchFives(ctx, "M-HIGH", &contracts.MatchFivesPayload{
		Players: []contracts.MatchPlayerFivesInput{{PlayerName: "strmshdw", Team: 1, HighFives: 2}},
	}); err != nil {
		t.Fatalf("SaveMatchFives M-HIGH: %v", err)
	}
	if _, err := store.SaveMatchFives(ctx, "M-LOWS", &contracts.MatchFivesPayload{
		Players: []contracts.MatchPlayerFivesInput{{PlayerName: "XanderBrendon", Team: 1, LowFives: 3}},
	}); err != nil {
		t.Fatalf("SaveMatchFives M-LOWS: %v", err)
	}

	byFives, total, err := store.ListHistoricalMatches(ctx, MatchFilter{SortBy: "fives", SortDir: "desc", Limit: 10})
	if err != nil || total != 3 {
		t.Fatalf("ListHistoricalMatches sort=fives err=%v total=%d", err, total)
	}
	if byFives[0].MatchGUID != "M-LOWS" || byFives[1].MatchGUID != "M-HIGH" || byFives[2].MatchGUID != "M-NONE" {
		t.Fatalf("unexpected sort=fives desc order: %s, %s, %s", byFives[0].MatchGUID, byFives[1].MatchGUID, byFives[2].MatchGUID)
	}

	byHigh, _, err := store.ListHistoricalMatches(ctx, MatchFilter{SortBy: "high_fives", SortDir: "desc", Limit: 10})
	if err != nil || byHigh[0].MatchGUID != "M-HIGH" {
		t.Fatalf("expected M-HIGH first under sort=high_fives desc, got err=%v first=%+v", err, byHigh[0])
	}

	byLowAsc, _, err := store.ListHistoricalMatches(ctx, MatchFilter{SortBy: "low_fives", SortDir: "asc", Limit: 10})
	if err != nil || byLowAsc[len(byLowAsc)-1].MatchGUID != "M-LOWS" {
		t.Fatalf("expected M-LOWS last under sort=low_fives asc, got err=%v last=%+v", err, byLowAsc[len(byLowAsc)-1])
	}
}
