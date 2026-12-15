import React from 'react';
import { SessionMatchDetail } from '../../types/api';
import {
  deltaInk,
  findMvp,
  formatAgo,
  formatArenaName,
  formatSigned,
  localTeamOf,
  outcomeOf,
  playlistLabels,
  rosterLine,
  teamName,
} from '../../utils/broadcast';
import { formatDuration } from '../../utils/formatters';
import { TeamBoxScore, sessionMatchRows } from '../common/BoxScore';
import { FivesCountBadges, matchFivesOf } from '../common/FivesBadges';
import { SectionLabel } from '../common/ui';
import type { TelemetryTab } from '../historical/HistoricalMatchDetailModal';

export interface LivePreviousMatchCardProps {
  match: SessionMatchDetail;
  onInspectPlayer?: (playerId: string, playerName?: string) => void;
  onOpenMatchTelemetry?: (match: SessionMatchDetail, initialTab?: TelemetryTab) => void;
}

const OUTCOME_WORD = { W: 'WIN', L: 'LOSS', D: 'DRAW' } as const;

export const LivePreviousMatchCard: React.FC<LivePreviousMatchCardProps> = ({
  match,
  onInspectPlayer,
  onOpenMatchTelemetry,
}) => {
  const outcome = outcomeOf(match.result);
  const localTeam = localTeamOf(match);
  const fives = matchFivesOf(match);
  const mvp = findMvp(match.players || [], match.winner_team, match.blue_score, match.orange_score);
  const winner =
    match.winner_team ??
    (match.blue_score > match.orange_score ? 0 : match.orange_score > match.blue_score ? 1 : null);
  const roster = rosterLine(match)
    .split(' vs ')
    .map((side) => side.toUpperCase())
    .join(' vs ');
  const arenaLabel = match.map_name ? formatArenaName(match.map_name).toUpperCase() : '';
  const showMmrDelta = match.mmr_change !== 0 || match.ending_mmr > 0;
  const slabText = (team: number) => `${teamName(team)}${team === localTeam ? ' · YOU' : ''}`;

  return (
    <section
      data-testid="live-previous-match"
      aria-label="Previous game box score"
      className="flex flex-col gap-3 font-display"
    >
      {/* Header + Quick Actions */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <SectionLabel>PREVIOUS GAME · {formatAgo(match.ended_at)}</SectionLabel>
        <div className="flex flex-wrap items-center gap-3">
          <FivesCountBadges lowFives={fives.lowFives} highFives={fives.highFives} compact />
          <button
            type="button"
            data-testid="prev-match-watch-replay-btn"
            onClick={() => onOpenMatchTelemetry?.(match, 'replay')}
            className="px-2.5 py-0.5 border border-blue-ink text-xs t-font-display font-extrabold uppercase tracking-wider t-text-blue text-blue-ink hover:bg-blue-slab hover:text-white t-radius cursor-pointer transition-colors"
          >
            ▶ 3D REPLAY
          </button>
          <button
            type="button"
            data-testid="prev-match-details-btn"
            onClick={() => onOpenMatchTelemetry?.(match, 'core')}
            className="text-sm t-font-display font-bold uppercase tracking-wider t-text-blue hover:underline cursor-pointer"
          >
            FULL DETAILS →
          </button>
        </div>
      </div>

      {/* Broadcast Score Plaque */}
      <div className="flex flex-wrap items-stretch surface-plaque border border-outline t-radius overflow-hidden">
        <div className="min-h-[60px] flex-[0_1_240px] min-w-[156px] t-bg-blue-slab bg-blue-slab t-on-slab flex items-center justify-between px-4 whitespace-nowrap overflow-hidden font-bold text-lg tracking-wider">
          <span
            data-testid="prev-match-outcome"
            className={`px-2 py-0.5 text-xs t-font-mono font-extrabold border ${
              outcome === 'L' ? 'hanko-seal-vermilion' : 'border-current'
            }`}
          >
            {outcome ? OUTCOME_WORD[outcome] : 'FINAL'}
          </span>
          <span>{slabText(0)}</span>
        </div>
        <div
          data-testid="prev-match-blue-score"
          className="min-h-[60px] w-[64px] surface-plaque border-x border-line t-text-blue text-blue-ink flex items-center justify-center font-extrabold text-4xl leading-none t-font-mono"
        >
          {match.blue_score}
        </div>
        <div
          data-testid="prev-match-orange-score"
          className="min-h-[60px] w-[64px] surface-plaque border-r border-line text-orange-ink flex items-center justify-center font-extrabold text-4xl leading-none t-font-mono"
        >
          {match.orange_score}
        </div>
        <div className="min-h-[60px] flex-[0_1_200px] min-w-[126px] t-bg-orange-slab bg-orange-slab t-on-slab flex items-center pl-4 whitespace-nowrap overflow-hidden font-bold text-lg tracking-wider">
          {slabText(1)}
        </div>

        <div className="flex-[1_1_340px] min-h-[60px] flex flex-wrap items-center justify-between gap-4 px-5 py-2 min-w-0">
          <div className="flex flex-col gap-0.5 min-w-0 font-semibold text-sm tracking-t8 text-muted">
            <div className="flex flex-wrap items-center gap-2 text-ink font-bold text-base">
              <span>{playlistLabels(match.playlist_id, match.playlist_name).name}</span>
              <span className="text-muted">·</span>
              <span className="t-font-mono">{formatDuration(match.duration_seconds)}</span>
              {match.overtime && (
                <span
                  data-testid="prev-match-ot-badge"
                  className="px-1.5 py-0.5 text-[10px] t-font-mono font-extrabold uppercase bg-loss/15 text-loss"
                >
                  OT
                </span>
              )}
              {arenaLabel && (
                <>
                  <span className="text-muted">·</span>
                  <span data-testid="prev-match-arena" className="text-sm text-muted uppercase">
                    {arenaLabel}
                  </span>
                </>
              )}
            </div>
            {roster && <span className="truncate">{roster}</span>}
          </div>

          {showMmrDelta && (
            <div className="flex items-center gap-2 shrink-0">
              <span
                data-testid="prev-match-mmr-delta"
                className={`font-extrabold text-2xl sm:text-3xl t-font-mono ${deltaInk(match.mmr_change)}`}
              >
                {formatSigned(match.mmr_change)}
              </span>
            </div>
          )}
        </div>
      </div>

      {/* Blue & Orange Box Score Tables */}
      {(match.players?.length ?? 0) > 0 && (
        <div className="grid gap-3 grid-cols-1 2xl:grid-cols-2">
          {[0, 1].map((team) => (
            <TeamBoxScore
              key={team}
              team={team as 0 | 1}
              label={`${teamName(team)}${winner === team ? ' · WIN' : ''}`}
              rows={sessionMatchRows(match, team, mvp?.player_id)}
              withRanks
              onPlayerClick={onInspectPlayer}
            />
          ))}
        </div>
      )}
    </section>
  );
};
