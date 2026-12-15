package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/dank/rl-api-utils/internal/ballchasing"
	"github.com/dank/rl-api-utils/internal/config"
	"github.com/dank/rl-api-utils/internal/contracts"
	"github.com/dank/rl-api-utils/internal/domain"
	"github.com/dank/rl-api-utils/internal/playertrack"
	"github.com/dank/rl-api-utils/internal/replayfives"
	"github.com/dank/rl-api-utils/internal/session"
	"github.com/dank/rl-api-utils/internal/storage"
	"github.com/dank/rl-api-utils/internal/syncer"
)

type fivesTestNoopSyncer struct{}

func (fivesTestNoopSyncer) RunCycle(_ context.Context) (*syncer.SyncStats, error) {
	return &syncer.SyncStats{}, nil
}

type fivesStubExtractor struct {
	mu      sync.Mutex
	results map[string]*contracts.MatchFivesPayload
	errs    map[string]error
	calls   []string
	doneCh  chan string
}

func (e *fivesStubExtractor) ExtractFile(_ context.Context, filePath string) (*contracts.MatchFivesPayload, error) {
	e.mu.Lock()
	e.calls = append(e.calls, filePath)
	err := e.errs[filePath]
	res := e.results[filePath]
	ch := e.doneCh
	e.mu.Unlock()
	if ch != nil {
		select {
		case ch <- filePath:
		default:
		}
	}
	if err != nil {
		return nil, err
	}
	if res == nil {
		return &contracts.MatchFivesPayload{}, nil
	}
	return res, nil
}

type fivesStubReplayFetcher struct {
	content []byte
}

func (f *fivesStubReplayFetcher) DownloadReplayFile(_ context.Context, _, destPath string) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return 0, err
	}
	if err := os.WriteFile(destPath, f.content, 0o644); err != nil {
		return 0, err
	}
	return int64(len(f.content)), nil
}

func (f *fivesStubReplayFetcher) FindReplayByMetadata(_ context.Context, _ ballchasing.ReplaySearchQuery) (*ballchasing.ReplayItem, error) {
	return nil, ballchasing.ErrNotFound
}

func seedDaemonFivesFixture(t *testing.T, store *storage.SQLiteStore, guid string, ts int64) {
	t.Helper()
	w := 1
	if err := store.SyncReplayStats(context.Background(), &storage.ReplayMatchStats{
		MatchGUID:   guid,
		MapName:     "FF_Dusk_P",
		Playlist:    11,
		BlueScore:   2,
		OrangeScore: 4,
		WinnerTeam:  &w,
		Date:        time.Unix(ts, 0).UTC().Format(time.RFC3339),
		Players: []storage.ReplayPlayerStats{
			{
				Name: "strmshdw", Platform: "Steam", OnlineID: "76561198000000001", Team: 1, IsLocal: true,
				Score: 671, Goals: 4, Saves: 1, Shots: 5,
				Core: &domain.CoreStats{Score: 671, Goals: 4, Saves: 1, Shots: 5},
			},
			{
				Name: "XanderBrendon", Platform: "Epic", OnlineID: "epic-xander-1", Team: 1,
				Score: 395, Assists: 3, Shots: 3,
				Core: &domain.CoreStats{Score: 395, Assists: 3, Shots: 3},
			},
			{
				Name: "Lucid_Network", Platform: "PlayStation", OnlineID: "psn-lucid-1", Team: 0,
				Score: 520, Goals: 2, Saves: 2, Shots: 4,
				Core: &domain.CoreStats{Score: 520, Goals: 2, Saves: 2, Shots: 4},
			},
		},
	}); err != nil {
		t.Fatalf("SyncReplayStats: %v", err)
	}
}

func TestDaemon_PostMatchFivesAndEndToEndAPIs(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	store, err := storage.NewSQLiteStore(filepath.Join(tmpDir, "daemon_fives.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	seedDaemonFivesFixture(t, store, "API-FIVES-1", 1765400000)

	tracker := session.NewSessionTracker(session.WithStateStore(store))
	tracker.SetLocalPlayerIDs([]string{"Steam|76561198000000001|0"})
	lt, wt := 1, 1
	tracker.ConcludeMatch(&playertrack.CurrentMatchResponse{
		MatchGUID: "API-FIVES-1", PlaylistID: 11, LocalTeam: &lt, WinnerTeam: &wt, Result: "victory",
		LocalPlayer: &playertrack.LobbyPlayer{
			PlayerID: "Steam|76561198000000001|0", Platform: "Steam", Name: "strmshdw", TeamNum: 1, IsLocal: true,
			Stats: playertrack.PlayerStatsSummary{Score: 671, Goals: 4},
		},
		Teammates: []playertrack.LobbyPlayer{
			{PlayerID: "Epic|epic-xander-1|0", Platform: "Epic", Name: "XanderBrendon", TeamNum: 1},
		},
		Opponents: []playertrack.LobbyPlayer{
			{PlayerID: "PlayStation|psn-lucid-1|0", Platform: "PlayStation", Name: "Lucid_Network", TeamNum: 0},
		},
	})

	cfg := &config.Config{
		Sync: config.SyncConfig{ReplayDir: tmpDir},
		PlayerTracking: config.PlayerTrackingConfig{
			LocalPlayerID:   "Steam|76561198000000001|0",
			LocalPlayerName: "strmshdw",
		},
	}
	d, err := New(fivesTestNoopSyncer{}, cfg, WithStateStore(store), WithSessionTracker(tracker))
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	handler := d.Handler(ctx)

	// Subscribe to SSE before POST to verify EventSessionUpdate broadcast.
	subCh, unsub := tracker.Subscribe()
	defer unsub()

	postBody := `{
		"players": [
			{"player_id":"76561198000000001","player_name":"strmshdw","team":1,"low_fives":0,"high_fives":1},
			{"player_name":"XanderBrendon","team":1,"low_fives":2,"high_fives":0},
			{"player_name":"Lucid_Network","team":0,"low_fives":1,"high_fives":0}
		],
		"events": [
			{"type":"low_five","timestamp_seconds":211.096,"frame":3685,"player_name":"XanderBrendon","team":1},
			{"type":"low_five","timestamp_seconds":76.105,"frame":1220,"player_name":"XanderBrendon","team":1},
			{"type":"high_five","timestamp_seconds":155.2,"frame":2500,"player_name":"strmshdw","team":1}
		]
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/matches/API-FIVES-1/fives", bytes.NewBufferString(postBody))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/matches/{guid}/fives status=%d body=%s", rec.Code, rec.Body.String())
	}

	var postResp MatchFivesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &postResp); err != nil {
		t.Fatalf("unmarshal postResp: %v", err)
	}
	if postResp.LowFives != 3 || postResp.HighFives != 1 || !postResp.FivesParsed || postResp.PlayersUpdated != 3 {
		t.Fatalf("unexpected POST response: %+v", postResp)
	}
	if postResp.Match == nil || postResp.Match.Stats == nil || len(postResp.Match.FivesEvents) != 3 {
		t.Fatalf("expected enriched match in POST response, got %+v", postResp.Match)
	}

	select {
	case ev := <-subCh:
		if ev.Event != session.EventSessionUpdate {
			t.Fatalf("expected EventSessionUpdate SSE, got %q", ev.Event)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected SSE session_update broadcast after POST /api/matches/{guid}/fives")
	}

	// Verify GET /api/matches/{guid}
	getMatchRec := httptest.NewRecorder()
	handler.ServeHTTP(getMatchRec, httptest.NewRequest(http.MethodGet, "/api/matches/API-FIVES-1", nil))
	if getMatchRec.Code != http.StatusOK {
		t.Fatalf("GET /api/matches/{guid} status=%d", getMatchRec.Code)
	}
	var matchDetail storage.HistoricalMatchRecord
	if err := json.Unmarshal(getMatchRec.Body.Bytes(), &matchDetail); err != nil {
		t.Fatalf("unmarshal matchDetail: %v", err)
	}
	if matchDetail.LowFives != 3 || matchDetail.HighFives != 1 || !matchDetail.FivesParsed || len(matchDetail.FivesEvents) != 3 {
		t.Fatalf("unexpected matchDetail fives: %+v", matchDetail)
	}

	// Verify GET /api/session
	sessRec := httptest.NewRecorder()
	handler.ServeHTTP(sessRec, httptest.NewRequest(http.MethodGet, "/api/session", nil))
	var sessResp session.SessionResponse
	if err := json.Unmarshal(sessRec.Body.Bytes(), &sessResp); err != nil {
		t.Fatalf("unmarshal session: %v", err)
	}
	if sessResp.TotalLowFives != 3 || sessResp.TotalHighFives != 1 {
		t.Fatalf("expected session LF=3 HF=1, got %d/%d", sessResp.TotalLowFives, sessResp.TotalHighFives)
	}

	// Verify GET /api/players?sort=fives
	playersRec := httptest.NewRecorder()
	handler.ServeHTTP(playersRec, httptest.NewRequest(http.MethodGet, "/api/players?sort=fives&order=desc", nil))
	var playersResp PlayerSearchResponse
	if err := json.Unmarshal(playersRec.Body.Bytes(), &playersResp); err != nil {
		t.Fatalf("unmarshal players: %v", err)
	}
	if len(playersResp.Players) < 2 || playersResp.Players[0].PlayerName != "XanderBrendon" || playersResp.Players[0].TotalLowFives != 2 {
		t.Fatalf("unexpected sorted players response: %+v", playersResp.Players)
	}

	// Verify GET /api/players/{id} for encountered and local player ("me")
	pDetailRec := httptest.NewRecorder()
	handler.ServeHTTP(pDetailRec, httptest.NewRequest(http.MethodGet, "/api/players/me", nil))
	var meDetail PlayerDetailResponse
	if err := json.Unmarshal(pDetailRec.Body.Bytes(), &meDetail); err != nil {
		t.Fatalf("unmarshal meDetail: %v", err)
	}
	if meDetail.TotalHighFives != 1 || meDetail.TotalLowFives != 0 {
		t.Fatalf("expected local player TotalHighFives=1, got LF=%d HF=%d", meDetail.TotalLowFives, meDetail.TotalHighFives)
	}

	// Verify validation errors (400 & 404)
	badReq := httptest.NewRequest(http.MethodPost, "/api/matches/API-FIVES-1/fives", bytes.NewBufferString(`{"events":[{"type":"invalid","timestamp_seconds":1,"frame":1,"player_name":"a","team":0}]}`))
	badRec := httptest.NewRecorder()
	handler.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid event type, got %d", badRec.Code)
	}

	notFoundReq := httptest.NewRequest(http.MethodPost, "/api/matches/DOES-NOT-EXIST/fives", bytes.NewBufferString(`{"players":[],"events":[]}`))
	notFoundRec := httptest.NewRecorder()
	handler.ServeHTTP(notFoundRec, notFoundReq)
	if notFoundRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing match, got %d", notFoundRec.Code)
	}
}

func TestDaemon_AsyncBallchasingDownloadAndStartupBackfill(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tmpDir := t.TempDir()
	store, err := storage.NewSQLiteStore(filepath.Join(tmpDir, "backfill.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	// Match 1: local file exists on disk -> startup backfill should parse it.
	localReplayPath := filepath.Join(tmpDir, "BACKFILL-1.replay")
	if err := os.WriteFile(localReplayPath, []byte("local-replay"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Match 2: corrupt local file -> startup backfill should mark parse error (-1).
	corruptReplayPath := filepath.Join(tmpDir, "BACKFILL-CORRUPT.replay")
	if err := os.WriteFile(corruptReplayPath, []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Match 3: Ballchasing-only replay served via GET /api/matches/{guid}/replay -> async extraction!
	seedDaemonFivesFixture(t, store, "BACKFILL-1", 1765400100)
	_ = store.MarkDownloaded(ctx, "BACKFILL-1", localReplayPath)

	seedDaemonFivesFixture(t, store, "BACKFILL-CORRUPT", 1765400200)
	_ = store.MarkDownloaded(ctx, "BACKFILL-CORRUPT", corruptReplayPath)

	seedDaemonFivesFixture(t, store, "BC-DOWNLOAD-1", 1765400300)
	_ = store.MarkUploaded(ctx, "BC-DOWNLOAD-1", "bc-id-1", "https://ballchasing.com/replay/bc-id-1")

	cachePath := filepath.Join(tmpDir, ballchasingCacheSubdir, "bc-id-1.replay")
	doneCh := make(chan string, 10)
	ext := &fivesStubExtractor{
		doneCh: doneCh,
		results: map[string]*contracts.MatchFivesPayload{
			localReplayPath: {
				Players: []contracts.MatchPlayerFivesInput{{PlayerName: "XanderBrendon", Team: 1, LowFives: 2}},
				Events:  []contracts.FivesEvent{{Type: "low_five", TimestampSeconds: 76.1, Frame: 1220, PlayerName: "XanderBrendon", Team: 1}},
			},
			cachePath: {
				Players: []contracts.MatchPlayerFivesInput{{PlayerName: "strmshdw", Team: 1, HighFives: 1}},
				Events:  []contracts.FivesEvent{{Type: "high_five", TimestampSeconds: 110.0, Frame: 2000, PlayerName: "strmshdw", Team: 1}},
			},
		},
		errs: map[string]error{
			corruptReplayPath: replayfives.ErrParseFailed,
		},
	}

	cfg := &config.Config{Sync: config.SyncConfig{ReplayDir: tmpDir}}
	d, err := New(
		fivesTestNoopSyncer{},
		cfg,
		WithStateStore(store),
		WithBallchasingClient(&fivesStubReplayFetcher{content: []byte("bc-replay-binary")}),
		WithFivesExtractor(ext),
	)
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	d.fivesBackfillThrottleIdle = time.Millisecond
	d.fivesBackfillThrottleActive = time.Millisecond

	// Run startup backfill directly and verify both parsed and corrupt handling.
	d.runFivesBackfillPass(ctx, store)

	m1, _ := store.GetMatch(ctx, "BACKFILL-1")
	if !m1.FivesParsed || m1.LowFives != 2 {
		t.Fatalf("expected BACKFILL-1 parsed with LF=2, got %+v", m1)
	}
	mCorrupt, _ := store.GetMatch(ctx, "BACKFILL-CORRUPT")
	if mCorrupt.FivesParsed || !mCorrupt.FivesParseFailed {
		t.Fatalf("expected BACKFILL-CORRUPT marked parse_failed, got %+v", mCorrupt)
	}

	// Trigger Ballchasing replay serve -> verify HTTP 200 AND async fives extraction completes!
	handler := d.Handler(ctx)
	dlRec := httptest.NewRecorder()
	handler.ServeHTTP(dlRec, httptest.NewRequest(http.MethodGet, "/api/matches/BC-DOWNLOAD-1/replay", nil))
	if dlRec.Code != http.StatusOK {
		t.Fatalf("GET /api/matches/BC-DOWNLOAD-1/replay status=%d body=%s", dlRec.Code, dlRec.Body.String())
	}

	// Wait for tracked async extraction goroutine to finish cleanly.
	d.wg.Wait()

	mBC, _ := store.GetMatch(ctx, "BC-DOWNLOAD-1")
	if !mBC.FivesParsed || mBC.HighFives != 1 || len(mBC.FivesEvents) != 1 {
		t.Fatalf("expected BC-DOWNLOAD-1 async-extracted with HF=1, got %+v", mBC)
	}
}

func TestDaemon_SessionOnlyFivesPush_PreservesBoxStatsAndReturnsPlayers(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	store, err := storage.NewSQLiteStore(filepath.Join(tmpDir, "session_only_fives.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	tracker := session.NewSessionTracker(session.WithStateStore(store))
	tracker.SetLocalPlayerIDs([]string{"Steam|76561198000000001|0"})

	lt, wt := 1, 1
	// Match exists ONLY in SessionTracker (NOT in SQLite matches table).
	tracker.ConcludeMatch(&playertrack.CurrentMatchResponse{
		MatchGUID: "SESS-ONLY-HTTP-1", PlaylistID: 11, LocalTeam: &lt, WinnerTeam: &wt, Result: "victory",
		LocalPlayer: &playertrack.LobbyPlayer{
			PlayerID: "Steam|76561198000000001|0", Platform: "Steam", Name: "strmshdw", TeamNum: 1, IsLocal: true,
			Stats: playertrack.PlayerStatsSummary{Score: 671, Goals: 4, Assists: 1, Saves: 2, Shots: 6, Demos: 3},
		},
		Teammates: []playertrack.LobbyPlayer{
			{
				PlayerID: "Epic|epic-xander-1|0", Platform: "Epic", Name: "XanderBrendon", TeamNum: 1,
				Stats: playertrack.PlayerStatsSummary{Score: 395, Goals: 1, Assists: 3, Saves: 1, Shots: 3, Demos: 1},
			},
		},
		Opponents: []playertrack.LobbyPlayer{
			{
				PlayerID: "PlayStation|psn-lucid-1|0", Platform: "PlayStation", Name: "Lucid_Network", TeamNum: 0,
				Stats: playertrack.PlayerStatsSummary{Score: 520, Goals: 2, Assists: 1, Saves: 2, Shots: 4, Demos: 2},
			},
		},
	})

	cfg := &config.Config{
		Sync: config.SyncConfig{ReplayDir: tmpDir},
		PlayerTracking: config.PlayerTrackingConfig{
			LocalPlayerID:   "Steam|76561198000000001|0",
			LocalPlayerName: "strmshdw",
		},
	}
	d, err := New(fivesTestNoopSyncer{}, cfg, WithStateStore(store), WithSessionTracker(tracker))
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	handler := d.Handler(ctx)

	postBody := `{
		"players": [
			{"player_id":"76561198000000001","player_name":"strmshdw","team":1,"low_fives":0,"high_fives":1},
			{"player_name":"XanderBrendon","team":1,"low_fives":2,"high_fives":0},
			{"player_name":"Lucid_Network","team":0,"low_fives":1,"high_fives":0}
		],
		"events": [
			{"type":"low_five","timestamp_seconds":76.105,"frame":1220,"player_name":"XanderBrendon","team":1},
			{"type":"low_five","timestamp_seconds":211.096,"frame":3685,"player_name":"XanderBrendon","team":1},
			{"type":"high_five","timestamp_seconds":155.2,"frame":2500,"player_name":"strmshdw","team":1}
		]
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/matches/SESS-ONLY-HTTP-1/fives", bytes.NewBufferString(postBody))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/matches/SESS-ONLY-HTTP-1/fives status=%d body=%s", rec.Code, rec.Body.String())
	}

	var postResp MatchFivesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &postResp); err != nil {
		t.Fatalf("unmarshal postResp: %v", err)
	}
	if postResp.Match != nil {
		t.Fatalf("expected Match omitted for session-only push, got %+v", postResp.Match)
	}
	if postResp.LowFives != 3 || postResp.HighFives != 1 || !postResp.FivesParsed || len(postResp.Players) != 3 {
		t.Fatalf("unexpected session-only POST response: %+v", postResp)
	}

	// Verify GET /api/session retains 100% of ForStats & AgainstStats box stats AND hydrates fives.
	sessRec := httptest.NewRecorder()
	handler.ServeHTTP(sessRec, httptest.NewRequest(http.MethodGet, "/api/session", nil))
	if sessRec.Code != http.StatusOK {
		t.Fatalf("GET /api/session status=%d", sessRec.Code)
	}
	var sessResp session.SessionResponse
	if err := json.Unmarshal(sessRec.Body.Bytes(), &sessResp); err != nil {
		t.Fatalf("unmarshal session: %v", err)
	}
	if sessResp.TotalLowFives != 3 || sessResp.TotalHighFives != 1 {
		t.Fatalf("expected session totals LF=3 HF=1, got %d/%d", sessResp.TotalLowFives, sessResp.TotalHighFives)
	}
	if sessResp.ForStats == nil ||
		sessResp.ForStats.TotalScore != 671 || sessResp.ForStats.TotalGoals != 4 ||
		sessResp.ForStats.TotalAssists != 1 || sessResp.ForStats.TotalSaves != 2 ||
		sessResp.ForStats.TotalShots != 6 || sessResp.ForStats.TotalDemosInflicted != 3 ||
		sessResp.ForStats.TotalHighFives != 1 || sessResp.ForStats.TotalLowFives != 0 {
		t.Fatalf("ForStats corrupted after session-only fives push: %+v", sessResp.ForStats)
	}
	if sessResp.AgainstStats == nil ||
		sessResp.AgainstStats.TotalScore != 520 || sessResp.AgainstStats.TotalGoals != 2 ||
		sessResp.AgainstStats.TotalAssists != 1 || sessResp.AgainstStats.TotalSaves != 2 ||
		sessResp.AgainstStats.TotalShots != 4 || sessResp.AgainstStats.TotalDemosInflicted != 2 ||
		sessResp.AgainstStats.TotalLowFives != 1 || sessResp.AgainstStats.TotalHighFives != 0 {
		t.Fatalf("AgainstStats corrupted after session-only fives push: %+v", sessResp.AgainstStats)
	}
	if len(sessResp.Matches) != 1 || !sessResp.Matches[0].FivesParsed || len(sessResp.Matches[0].Players) != 3 {
		t.Fatalf("unexpected session match after push: %+v", sessResp.Matches)
	}
	for _, p := range sessResp.Matches[0].Players {
		if p.Name == "XanderBrendon" && (p.LowFives != 2 || p.Stats.Score != 395) {
			t.Fatalf("XanderBrendon fives/stats mismatch: %+v", p)
		}
		if p.Name == "strmshdw" && (p.HighFives != 1 || p.Stats.Score != 671) {
			t.Fatalf("strmshdw fives/stats mismatch: %+v", p)
		}
		if p.Name == "Lucid_Network" && (p.LowFives != 1 || p.Stats.Score != 520) {
			t.Fatalf("Lucid_Network fives/stats mismatch: %+v", p)
		}
	}
}
