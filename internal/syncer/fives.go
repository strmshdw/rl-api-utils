package syncer

import (
	"context"
	"log/slog"
	"strings"

	"github.com/dank/rl-api-utils/internal/storage"
)

func (s *Syncer) extractAndSaveMatchFives(ctx context.Context, matchGUID, replayPath string) {
	if s.fivesExtractor == nil || strings.TrimSpace(matchGUID) == "" || strings.TrimSpace(replayPath) == "" {
		return
	}
	fivesStore, ok := s.store.(storage.MatchFivesStore)
	if !ok {
		return
	}
	if ctx.Err() != nil {
		return
	}

	payload, err := s.fivesExtractor.ExtractFile(ctx, replayPath)
	if err != nil {
		if isContextCanceled(ctx, err) {
			return
		}
		s.logger.Warn("failed to extract low/high fives from downloaded replay",
			slog.String("guid", matchGUID),
			slog.String("local_path", replayPath),
			slog.Any("error", err),
		)
		return
	}

	res, err := fivesStore.SaveMatchFives(ctx, matchGUID, payload)
	if err != nil {
		if isContextCanceled(ctx, err) {
			return
		}
		s.logger.Warn("failed to persist extracted low/high fives",
			slog.String("guid", matchGUID),
			slog.Any("error", err),
		)
		return
	}
	if res != nil && (res.LowFives > 0 || res.HighFives > 0) {
		s.logger.Info("extracted low/high fives from downloaded replay",
			slog.String("guid", res.MatchGUID),
			slog.Int("low_fives", res.LowFives),
			slog.Int("high_fives", res.HighFives),
			slog.Int("events", len(res.FivesEvents)),
		)
	}
}
