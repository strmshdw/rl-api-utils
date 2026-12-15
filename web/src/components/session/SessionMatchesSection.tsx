import React from 'react';
import { SessionMatchDetail } from '../../types/api';
import {
  deltaInk,
  findMvp,
  formatAgo,
  formatSigned,
  localTeamOf,
  outcomeOf,
  playlistLabels,
  rosterLine,
  zeroInk,
} from '../../utils/broadcast';
import { formatDuration } from '../../utils/formatters';
import { STAT_LABEL_CLASS } from '../../utils/statColors';
import {
  COLUMN_HEADER,
  EmptyLine,
  MvpChip,
  ResultSlab,
  SectionLabel,
  Segmented,
} from '../common/ui';
import { FivesCountBadges, matchFivesOf } from '../common/FivesBadges';

export type OutcomeFilter = 'all' | 'victory' | 'defeat';

const OUTCOME_OPTIONS = [
  ['all', 'ALL'],
  ['victory', 'WINS'],
  ['defeat', 'LOSSES'],
] as const;

const ROW_GRID = '72px 120px minmax(0,1fr) 58px 58px 58px 94px 92px 92px';

const SessionMatchRow: React.FC<{
  match: SessionMatchDetail;
  onOpen: () => void;
  onWatchReplay?: () => void;
}> = ({
  match,
  onOpen,
  onWatchReplay,
}) => {
  const localTeam = localTeamOf(match);
  const us = localTeam === 0 ? match.blue_score : match.orange_score;
  const them = localTeam === 0 ? match.orange_score : match.blue_score;
  const local = match.players?.find((p) => p.is_local);
  const fives = matchFivesOf(match);
  const mvp = findMvp(match.players || [], match.winner_team, match.blue_score, match.orange_score);
  const isLocalMvp = !!local && mvp?.player_id === local.player_id;
  const stat = (v: number | undefined, colorClass: string) =>
    local?.stats ? (
      <span className={zeroInk(v || 0, colorClass)}>{v || 0}</span>
    ) : (
      <span className="text-faint">—</span>
    );

  return (
    <div
      role="button"
      tabIndex={0}
      data-testid="session-match-row"
      onClick={onOpen}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          onOpen();
        }
      }}
      className="grid gap-x-2 items-center h-[72px] bg-panel hover:bg-panel-hover cursor-pointer transition-colors duration-120 outline-none focus-visible:bg-panel-hover t-border border border-line"
      style={{ gridTemplateColumns: ROW_GRID }}
    >
      <ResultSlab outcome={outcomeOf(match.result)} className="text-[22px]" />
      <div className="flex items-center gap-2 pl-[22px] font-extrabold text-[38px] leading-none t-font-mono">
        <span className={localTeam === 0 ? 'text-blue-ink' : 'text-orange-ink'}>{us}</span>
        <span className="text-faint text-[26px]">–</span>
        <span className={localTeam === 0 ? 'text-orange-ink' : 'text-blue-ink'}>{them}</span>
      </div>
      <div className="flex flex-col gap-[3px] min-w-0 pr-4">
        <div className="flex items-center gap-2.5 font-bold text-lg tracking-t6 min-w-0">
          <span className="truncate">
            {playlistLabels(match.playlist_id, match.playlist_name).name}
          </span>
          <span className="text-sm text-muted font-semibold t-font-mono">
            {formatDuration(match.duration_seconds)}
          </span>
          {isLocalMvp && <MvpChip large />}
          <FivesCountBadges lowFives={fives.lowFives} highFives={fives.highFives} compact />
          {onWatchReplay && (
            <button
              type="button"
              data-testid="session-watch-replay-btn"
              onClick={(e) => {
                e.stopPropagation();
                onWatchReplay();
              }}
              className="px-2 py-0.5 text-xs font-extrabold uppercase tracking-wider border border-blue-ink/60 text-blue-ink hover:bg-blue-slab hover:text-white hover:border-blue-slab t-radius cursor-pointer transition-colors shrink-0"
              title="Open 3D Replay Viewer for this match"
            >
              ▶ 3D
            </button>
          )}
        </div>
        <div className="font-medium text-sm tracking-t6 text-muted truncate">
          {rosterLine(match)}
        </div>
      </div>
      <span className="text-right font-bold text-[26px] t-font-mono">
        {stat(local?.stats?.goals, STAT_LABEL_CLASS.goals)}
      </span>
      <span className="text-right font-bold text-[26px] t-font-mono">
        {stat(local?.stats?.assists, STAT_LABEL_CLASS.assists)}
      </span>
      <span className="text-right font-bold text-[26px] t-font-mono">
        {stat(local?.stats?.saves, STAT_LABEL_CLASS.saves)}
      </span>
      <span className="text-right font-bold text-[26px] t-font-mono">
        {local?.stats ? (
          <span className={STAT_LABEL_CLASS.score}>{local.stats.score}</span>
        ) : (
          <span className="text-faint">—</span>
        )}
      </span>
      <span
        className={`text-right font-extrabold text-[26px] t-font-mono ${deltaInk(
          match.mmr_change,
        )}`}
      >
        {formatSigned(match.mmr_change)}
      </span>
      <span className="text-right pr-[22px] font-semibold text-sm tracking-t8 text-muted whitespace-nowrap">
        {formatAgo(match.ended_at, false)}
      </span>
    </div>
  );
};

interface SessionMatchesSectionProps {
  totalMatchCount: number;
  sessionMatchCount?: number;
  rows: SessionMatchDetail[];
  outcomeFilter: OutcomeFilter;
  onOutcomeChange: (next: OutcomeFilter) => void;
  onOpenMatch: (match: SessionMatchDetail) => void;
  onWatchReplay?: (match: SessionMatchDetail) => void;
}

export const SessionMatchesSection: React.FC<SessionMatchesSectionProps> = ({
  totalMatchCount,
  sessionMatchCount,
  rows,
  outcomeFilter,
  onOutcomeChange,
  onOpenMatch,
  onWatchReplay,
}) => (
  <>
    <div className="flex flex-wrap justify-between items-center gap-4 pt-4 pb-2">
      <SectionLabel>
        SESSION MATCHES ({rows.length}) · CLICK ANY ROW FOR 5-TAB TELEMETRY
      </SectionLabel>
      <div className="flex flex-wrap items-center gap-3">
        <Segmented
          label="Filter by result"
          options={OUTCOME_OPTIONS}
          value={outcomeFilter}
          onChange={onOutcomeChange}
        />
      </div>
    </div>

    {(sessionMatchCount ?? totalMatchCount) === 0 ? (
      <EmptyLine>NO MATCHES THIS SESSION YET</EmptyLine>
    ) : rows.length === 0 ? (
      <EmptyLine>
        NO{' '}
        {outcomeFilter === 'victory'
          ? 'WINS'
          : outcomeFilter === 'defeat'
          ? 'LOSSES'
          : 'MATCHES'}{' '}
        THIS SESSION YET
      </EmptyLine>
    ) : (
      <div
        role="region"
        aria-label="Session match list"
        tabIndex={0}
        className="overflow-x-auto"
      >
        <div className="min-w-[820px]">
          <div
            className={`grid gap-x-2 pb-2 ${COLUMN_HEADER}`}
            style={{ gridTemplateColumns: ROW_GRID }}
          >
            <span />
            <span className={STAT_LABEL_CLASS.score}>SCORE</span>
            <span>MATCH</span>
            <span className={`text-right ${STAT_LABEL_CLASS.goals}`}>G</span>
            <span className={`text-right ${STAT_LABEL_CLASS.assists}`}>A</span>
            <span className={`text-right ${STAT_LABEL_CLASS.saves}`}>SV</span>
            <span className={`text-right ${STAT_LABEL_CLASS.score}`}>PTS</span>
            <span className={`text-right ${STAT_LABEL_CLASS.mmr}`}>MMR</span>
            <span className="text-right pr-[22px]">WHEN</span>
          </div>
          <div className="flex flex-col gap-1.5">
            {rows.map((m) => (
              <SessionMatchRow
                key={m.match_guid}
                match={m}
                onOpen={() => onOpenMatch(m)}
                onWatchReplay={onWatchReplay ? () => onWatchReplay(m) : undefined}
              />
            ))}
          </div>
        </div>
      </div>
    )}
  </>
);
