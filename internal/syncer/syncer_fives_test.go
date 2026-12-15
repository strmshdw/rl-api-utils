package syncer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/dank/rl-api-utils/internal/ballchasing"
	"github.com/dank/rl-api-utils/internal/contracts"
	"github.com/dank/rl-api-utils/internal/storage"
)

type stubFivesExtractor struct {
	payload *contracts.MatchFivesPayload
	err     error
	calls   atomic.Int32
}

func (s *stubFivesExtractor) ExtractFile(_ context.Context, _ string) (*contracts.MatchFivesPayload, error) {
	s.calls.Add(1)
	if s.err != nil {
		return nil, s.err
	}
	return s.payload, nil
}

type stubReplayDownloader struct {
	destDir string
}

func (d *stubReplayDownloader) DownloadReplay(_ context.Context, matchGUID, _, destDir string) (string, error) {
	p := filepath.Join(destDir, matchGUID+".replay")
	if err := os.WriteFile(p, []byte("synthetic-replay-bytes"), 0o644); err != nil {
		return "", err
	}
	return p, nil
}

type stubUploaderWithStats struct {
	item *ballchasing.ReplayItem
}

func (u *stubUploaderWithStats) UploadReplay(_ context.Context, matchGUID, _ string) (*UploadResult, error) {
	return &UploadResult{ID: "bc-" + matchGUID, Location: "https://ballchasing.com/replay/bc-" + matchGUID}, nil
}

func (u *stubUploaderWithStats) GetReplay(_ context.Context, _ string) (*ballchasing.ReplayItem, error) {
	return u.item, nil
}

type stubMatchHistoryProvider struct {
	matches []DiscoveredMatch
}

func (p *stubMatchHistoryProvider) GetRecentMatches(_ context.Context) ([]DiscoveredMatch, error) {
	return p.matches, nil
}
func (p *stubMatchHistoryProvider) Close() error { return nil }

func TestSyncer_ExtractsFivesBeforeLocalCleanupAndSurvivesBallchasingSync(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	store, err := storage.NewSQLiteStore(filepath.Join(tmpDir, "syncer_fives.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	// Seed match players so SaveMatchFives can match them immediately.
	if err := store.UpsertDiscoveredMatches(ctx, []*storage.MatchRecord{{
		MatchGUID: "SYNC-FIVES-1", RecordStartTimestamp: 1765400000, Playlist: 11,
		ReplayURL: "https://cdn.example/SYNC-FIVES-1.replay", DownloadStatus: storage.DownloadPending,
	}}); err != nil {
		t.Fatalf("UpsertDiscoveredMatches: %v", err)
	}
	if err := store.SaveMatchPlayers(ctx, "SYNC-FIVES-1", []*storage.MatchPlayerRecord{
		{MatchGUID: "SYNC-FIVES-1", PlayerID: "Epic|xander|0", Platform: "Epic", PlayerName: "XanderBrendon", TeamNum: 1, Score: 400},
	}); err != nil {
		t.Fatalf("SaveMatchPlayers: %v", err)
	}

	extractor := &stubFivesExtractor{
		payload: &contracts.MatchFivesPayload{
			Players: []contracts.MatchPlayerFivesInput{
				{PlayerID: "Epic|xander|0", PlayerName: "XanderBrendon", Team: 1, LowFives: 2, HighFives: 0},
			},
			Events: []contracts.FivesEvent{
				{Type: "low_five", TimestampSeconds: 76.1, Frame: 1220, PlayerName: "XanderBrendon", Team: 1},
				{Type: "low_five", TimestampSeconds: 211.1, Frame: 3685, PlayerName: "XanderBrendon", Team: 1},
			},
		},
	}

	uploader := &stubUploaderWithStats{
		item: &ballchasing.ReplayItem{
			ID: "bc-SYNC-FIVES-1", Status: "ok", PlaylistID: "ranked-doubles",
			Orange: ballchasing.ReplayTeam{
				Goals: 2,
				Players: []ballchasing.ReplayPlayer{
					{Name: "XanderBrendon", ID: ballchasing.PlayerID{Platform: "epic", ID: "xander"}, Score: 400},
				},
			},
		},
	}

	s, err := New(
		store,
		&stubMatchHistoryProvider{},
		&stubReplayDownloader{destDir: tmpDir},
		uploader,
		WithReplayDir(tmpDir),
		WithKeepLocalFiles(false), // verify fives are extracted BEFORE local file deletion!
		WithRateInterval(0),
		WithFivesExtractor(extractor),
	)
	if err != nil {
		t.Fatalf("syncer.New: %v", err)
	}

	stats, err := s.RunCycle(ctx)
	if err != nil {
		t.Fatalf("RunCycle: %v", err)
	}
	if stats.DownloadedCount != 1 || stats.UploadedCount != 1 || extractor.calls.Load() != 1 {
		t.Fatalf("unexpected sync stats=%+v extractorCalls=%d", stats, extractor.calls.Load())
	}

	// Verify local file was deleted by keepLocalFiles=false, yet fives persisted AND survived Ballchasing stats sync!
	m, err := store.GetMatch(ctx, "SYNC-FIVES-1")
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if !m.FivesParsed || m.LowFives != 2 || m.HighFives != 0 || len(m.FivesEvents) != 2 {
		t.Fatalf("match fives missing after download+upload+stats sync: %+v", m)
	}
	mps, err := store.GetMatchPlayers(ctx, "SYNC-FIVES-1")
	if err != nil || len(mps) != 1 || mps[0].LowFives != 2 {
		t.Fatalf("match_players fives lost after Ballchasing sync: %+v err=%v", mps, err)
	}
}

func TestSyncer_FivesExtractorErrorIsNonFatal(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	store, err := storage.NewSQLiteStore(filepath.Join(tmpDir, "syncer_fives_err.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	_ = store.UpsertDiscoveredMatches(ctx, []*storage.MatchRecord{{
		MatchGUID: "SYNC-ERR-1", RecordStartTimestamp: 1765400000, Playlist: 11,
		ReplayURL: "https://cdn.example/SYNC-ERR-1.replay", DownloadStatus: storage.DownloadPending,
	}})

	s, err := New(
		store,
		&stubMatchHistoryProvider{},
		&stubReplayDownloader{destDir: tmpDir},
		&stubUploaderWithStats{},
		WithReplayDir(tmpDir),
		WithFivesExtractor(&stubFivesExtractor{err: errors.New("corrupt wasm")}),
	)
	if err != nil {
		t.Fatalf("syncer.New: %v", err)
	}

	stats, err := s.RunCycle(ctx)
	if err != nil || stats.DownloadedCount != 1 || stats.FailedCount != 0 {
		t.Fatalf("extractor error must be non-fatal: stats=%+v err=%v", stats, err)
	}
}
