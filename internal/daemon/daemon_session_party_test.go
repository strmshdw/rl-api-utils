package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dank/rl-api-utils/internal/config"
	"github.com/dank/rl-api-utils/internal/contracts"
	"github.com/dank/rl-api-utils/internal/playertrack"
	"github.com/dank/rl-api-utils/internal/session"
	"github.com/dank/rl-api-utils/internal/statsapi"
	"github.com/dank/rl-api-utils/internal/storage"
)

type sseFrame struct {
	Event string
	Data  string
}

func readSSEFrames(ctx context.Context, resp *http.Response) <-chan sseFrame {
	out := make(chan sseFrame, 32)
	go func() {
		defer close(out)
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		var curEvent, curData string
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, ":") {
				continue
			}
			if line == "" {
				if curEvent != "" || curData != "" {
					select {
					case out <- sseFrame{Event: curEvent, Data: curData}:
					case <-ctx.Done():
						return
					}
					curEvent, curData = "", ""
				}
				continue
			}
			if strings.HasPrefix(line, "event: ") {
				curEvent = strings.TrimSpace(strings.TrimPrefix(line, "event: "))
			} else if strings.HasPrefix(line, "data: ") {
				curData = strings.TrimPrefix(line, "data: ")
			}
		}
	}()
	return out
}

func TestDaemon_LivePartySessionUpdateSSEAndREST(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tmpDir := t.TempDir()
	store, err := storage.NewSQLiteStore(filepath.Join(tmpDir, "daemon_party.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	// Seed friend's ranks in SQLite and Game 1 historical record (with MapName, Overtime, and Fives).
	if err := store.UpsertPlayer(ctx, &storage.PlayerRecord{
		PlayerID:    "Epic|duo_friend_1|0",
		Platform:    "Epic",
		PlayerName:  "DuoPal",
		RanksJSON:   `{"11":{"playlist_id":11,"playlist_name":"Ranked Doubles (2v2)","tier":14,"division":2,"rank_name":"Champion II Division III","short_rank":"C2 · Div III","mmr":1295}}`,
		FirstSeenAt: time.Now().UTC(),
		LastSeenAt:  time.Now().UTC(),
	}); err != nil {
		t.Fatalf("UpsertPlayer: %v", err)
	}
	w0 := 0
	if err := store.SyncReplayStats(ctx, &storage.ReplayMatchStats{
		MatchGUID:   "PARTY-GAME-1",
		MapName:     "UtopiaStadium_P",
		Playlist:    11,
		BlueScore:   3,
		OrangeScore: 2,
		WinnerTeam:  &w0,
		Overtime:    true,
		Date:        time.Now().UTC().Format(time.RFC3339),
		Players: []storage.ReplayPlayerStats{
			{Name: "LocalHero", Platform: "Steam", OnlineID: "76561198000000001", Team: 0, IsLocal: true, Score: 520, Goals: 2, Assists: 1, Saves: 2, Shots: 5},
			{Name: "DuoPal", Platform: "Epic", OnlineID: "duo_friend_1", Team: 0, Score: 460, Goals: 1, Assists: 2, Saves: 3, Shots: 3, Demos: 1},
			{Name: "OppOne", Platform: "Steam", OnlineID: "76561198000000099", Team: 1, Score: 390, Goals: 2},
		},
	}); err != nil {
		t.Fatalf("SyncReplayStats: %v", err)
	}
	if _, err := store.SaveMatchFives(ctx, "PARTY-GAME-1", &contracts.MatchFivesPayload{
		Players: []contracts.MatchPlayerFivesInput{
			{PlayerID: "Epic|duo_friend_1|0", PlayerName: "DuoPal", Team: 0, LowFives: 2, HighFives: 1},
		},
		Events: []contracts.FivesEvent{
			{Type: "low_five", TimestampSeconds: 45, Frame: 1350, PlayerName: "DuoPal", PlayerID: "Epic|duo_friend_1|0", Team: 0},
			{Type: "low_five", TimestampSeconds: 95, Frame: 2850, PlayerName: "DuoPal", PlayerID: "Epic|duo_friend_1|0", Team: 0},
			{Type: "high_five", TimestampSeconds: 185, Frame: 5550, PlayerName: "DuoPal", PlayerID: "Epic|duo_friend_1|0", Team: 0},
		},
	}); err != nil {
		t.Fatalf("SaveMatchFives: %v", err)
	}

	cfg := &config.Config{
		Sync: config.SyncConfig{ReplayDir: tmpDir},
		PlayerTracking: config.PlayerTrackingConfig{
			Enabled:         true,
			LocalPlayerID:   "Steam|76561198000000001|0",
			LocalPlayerName: "LocalHero",
		},
	}
	pt, err := playertrack.NewTracker(store, playertrack.NewNoOpRankClient(), cfg.PlayerTracking, cfg.Auth)
	if err != nil {
		t.Fatalf("playertrack.NewTracker: %v", err)
	}
	defer pt.Close()

	st := session.NewSessionTracker(session.WithStateStore(store))
	st.SetLocalPlayerIDs([]string{"Steam|76561198000000001|0"})

	d, err := New(fivesTestNoopSyncer{}, cfg, WithStateStore(store), WithPlayerTracker(pt), WithSessionTracker(st))
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}

	// Play and conclude Game 1 with DuoPal on Team 0.
	g1Players := []statsapi.StatsPlayer{
		{Name: "LocalHero", PrimaryId: "Steam|76561198000000001|0", TeamNum: 0, Score: 520, Goals: 2, Assists: 1, Saves: 2, Shots: 5},
		{Name: "DuoPal", PrimaryId: "Epic|duo_friend_1|0", TeamNum: 0, Score: 460, Goals: 1, Assists: 2, Saves: 3, Shots: 3, Demos: 1},
		{Name: "OppOne", PrimaryId: "Steam|76561198000000099|0", TeamNum: 1, Score: 390, Goals: 2},
	}
	if err := pt.OnUpdateGameState(ctx, "PARTY-GAME-1", 11, g1Players, &statsapi.StatsGame{PlaylistId: 11, TimeSeconds: 12, Overtime: true}); err != nil {
		t.Fatalf("OnUpdateGameState G1: %v", err)
	}
	if err := pt.OnMatchEnded(ctx, "PARTY-GAME-1", &w0); err != nil {
		t.Fatalf("OnMatchEnded G1: %v", err)
	}

	srv := httptest.NewServer(d.Handler(ctx))
	defer srv.Close()

	// Connect SSE stream and confirm initial session_update has MapName, Overtime, and 0 party teammates.
	sseReq, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	sseResp, err := srv.Client().Do(sseReq)
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	defer sseResp.Body.Close()

	frames := readSSEFrames(ctx, sseResp)
	select {
	case initial := <-frames:
		if initial.Event != session.EventSessionUpdate {
			t.Fatalf("expected initial session_update, got %q", initial.Event)
		}
		var initSess session.SessionResponse
		if err := json.Unmarshal([]byte(initial.Data), &initSess); err != nil {
			t.Fatalf("unmarshal initial session_update: %v", err)
		}
		if len(initSess.Matches) != 1 || initSess.Matches[0].MapName != "UtopiaStadium_P" || !initSess.Matches[0].Overtime {
			t.Fatalf("expected Game 1 metadata hydrated (UtopiaStadium_P, OT=true), got %+v", initSess.Matches)
		}
		if len(initSess.PartyTeammates) != 0 {
			t.Fatalf("expected 0 party teammates after Game 1, got %+v", initSess.PartyTeammates)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for initial SSE session_update")
	}

	// Now start Game 2 LIVE with DuoPal on Team 1 alongside LocalHero!
	g2Players := []statsapi.StatsPlayer{
		{Name: "LocalHero", PrimaryId: "Steam|76561198000000001|0", TeamNum: 1, Score: 0},
		{Name: "DuoPal", PrimaryId: "Epic|duo_friend_1|0", TeamNum: 1, Score: 0},
		{Name: "OppTwo", PrimaryId: "Steam|76561198000000077|0", TeamNum: 0, Score: 0},
	}
	if err := pt.OnUpdateGameState(ctx, "PARTY-GAME-2", 11, g2Players, &statsapi.StatsGame{PlaylistId: 11, TimeSeconds: 300}); err != nil {
		t.Fatalf("OnUpdateGameState G2: %v", err)
	}

	// Expect SSE to push both match_update and a fresh session_update detecting DuoPal as party teammate!
	var sawMatchUpdate bool
	var liveSessionUpdate *session.SessionResponse
	deadline := time.After(3 * time.Second)
	for !sawMatchUpdate || liveSessionUpdate == nil {
		select {
		case f, ok := <-frames:
			if !ok {
				t.Fatal("SSE stream closed unexpectedly")
			}
			switch f.Event {
			case session.EventMatchUpdate:
				sawMatchUpdate = true
			case session.EventSessionUpdate:
				var decoded session.SessionResponse
				if err := json.Unmarshal([]byte(f.Data), &decoded); err != nil {
					t.Fatalf("unmarshal live session_update: %v", err)
				}
				if len(decoded.PartyTeammates) > 0 {
					liveSessionUpdate = &decoded
				}
			}
		case <-deadline:
			t.Fatalf("timed out waiting for live party SSE update (sawMatchUpdate=%v, liveSessionUpdate=%v)", sawMatchUpdate, liveSessionUpdate != nil)
		}
	}

	ptResp := liveSessionUpdate.PartyTeammates[0]
	if ptResp.Name != "DuoPal" || !ptResp.IsInCurrentMatch || ptResp.GamesTogether != 1 || ptResp.WinsTogether != 1 {
		t.Fatalf("unexpected live SSE party teammate: %+v", ptResp)
	}
	if ptResp.Score != 460 || ptResp.Goals != 1 || ptResp.Assists != 2 || ptResp.Saves != 3 || ptResp.Demos != 1 {
		t.Fatalf("unexpected live SSE party stats: %+v", ptResp)
	}
	if ptResp.LowFives != 2 || ptResp.HighFives != 1 {
		t.Fatalf("expected DuoPal fives 2/1 in live SSE payload, got %d/%d", ptResp.LowFives, ptResp.HighFives)
	}
	if ptResp.CurrentRank == nil || ptResp.CurrentRank.MMR != 1295 {
		t.Fatalf("expected DB-hydrated CurrentRank (1295 MMR), got %+v", ptResp.CurrentRank)
	}

	// Verify GET /api/session REST endpoint matches immediately too.
	restResp, err := srv.Client().Get(srv.URL + "/api/session")
	if err != nil {
		t.Fatalf("GET /api/session: %v", err)
	}
	defer restResp.Body.Close()
	if restResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK from GET /api/session, got %d", restResp.StatusCode)
	}
	var restSession session.SessionResponse
	if err := json.NewDecoder(restResp.Body).Decode(&restSession); err != nil {
		t.Fatalf("decode GET /api/session: %v", err)
	}
	if len(restSession.PartyTeammates) != 1 || restSession.PartyTeammates[0].PlayerID != "Epic|duo_friend_1|0" || !restSession.PartyTeammates[0].IsInCurrentMatch {
		t.Fatalf("unexpected REST GET /api/session party_teammates: %+v", restSession.PartyTeammates)
	}
	if len(restSession.Matches) != 1 || restSession.Matches[0].MapName != "UtopiaStadium_P" || !restSession.Matches[0].Overtime {
		t.Fatalf("unexpected REST previous match metadata: %+v", restSession.Matches)
	}
}
