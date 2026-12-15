import React, { useMemo, useState } from 'react';
import { CurrentMatchResponse, PlayerPlaylistRank, SessionResponse } from '../../types/api';
import {
  deltaInk,
  formatElapsed,
  formatMmr,
  formatPct,
  formatRecord,
  formatSigned,
  playlistLabels,
  recordInk,
  shortRank,
  summarizeSession,
  summarizeSessionPlaylists,
} from '../../utils/broadcast';
import { buildLiveSessionPartyStats, LiveSessionMemberRow } from '../../utils/liveSessionParty';
import { STAT_LABEL_CLASS } from '../../utils/statColors';
import { FivesCountBadges } from '../common/FivesBadges';
import { PlatformBadge } from '../common/PlatformBadge';
import { GhostButton, PANEL_LABEL, RecordCells, SectionLabel } from '../common/ui';
import { useDashboard } from '../../context/DashboardContext';

export interface LiveSessionSummaryPanelProps {
  session: SessionResponse;
  liveMatch: CurrentMatchResponse;
  onShowSession: () => void;
  onInspectPlayer?: (playerId: string, playerName?: string) => void;
}

const PARTY_TABLE_GRID =
  'minmax(220px,2.45fr) minmax(88px,0.82fr) minmax(104px,1.0fr) minmax(62px,0.68fr) repeat(5,minmax(48px,0.58fr))';

function hasUsableLocalRank(rank?: PlayerPlaylistRank): boolean {
  if (!rank) return false;
  if (rank.mmr > 0 || rank.tier > 0) return true;
  const label = (rank.rank_name || rank.short_rank || '').trim().toUpperCase();
  return Boolean(label && label !== 'UNRANKED');
}

function resolveLocalLiveRank(
  liveMatch: CurrentMatchResponse,
  playlistId: number,
  sessionLocalRanks?: Record<string, PlayerPlaylistRank>,
): PlayerPlaylistRank | undefined {
  const lp = liveMatch.local_player;
  const pidKey = playlistId > 0 ? String(playlistId) : '';
  if (lp) {
    if (pidKey && hasUsableLocalRank(lp.ranks?.[pidKey])) {
      return lp.ranks![pidKey];
    }
    if (
      hasUsableLocalRank(lp.current_rank) &&
      (!playlistId || !lp.current_rank!.playlist_id || lp.current_rank!.playlist_id === playlistId)
    ) {
      return lp.current_rank;
    }
  }
  if (pidKey && hasUsableLocalRank(sessionLocalRanks?.[pidKey])) {
    return sessionLocalRanks![pidKey];
  }
  return undefined;
}

function formatStatPrimary(value: number, isAvg: boolean, decimals: number): string {
  if (!isAvg) return Math.round(value).toString();
  return decimals === 0 ? Math.round(value).toString() : value.toFixed(decimals);
}

export const LiveSessionSummaryPanel: React.FC<LiveSessionSummaryPanelProps> = ({
  session,
  liveMatch,
  onShowSession,
  onInspectPlayer,
}) => {
  const { platformDisplay } = useDashboard();
  const [primaryMode, setPrimaryMode] = useState<'avg' | 'total'>('avg');

  const summary = useMemo(() => summarizeSession(session), [session]);
  const playlistItems = useMemo(() => summarizeSessionPlaylists(session), [session]);
  const partySummary = useMemo(
    () => buildLiveSessionPartyStats(session, liveMatch),
    [session, liveMatch],
  );

  const activePlaylistId = liveMatch.playlist_id || 0;
  const activePlLabels = playlistLabels(activePlaylistId, liveMatch.playlist_name);
  const activePlStats = activePlaylistId > 0 ? session.playlists?.[String(activePlaylistId)] : undefined;
  const activeLocalRank = resolveLocalLiveRank(liveMatch, activePlaylistId, session.local_ranks);
  const activeCurrentMmr = activePlStats?.current_mmr || activeLocalRank?.mmr || 0;
  const activeRankText = activeLocalRank
    ? shortRank(
        activeLocalRank.rank_name,
        activeLocalRank.division,
        activeLocalRank.short_rank,
        activeLocalRank.tier,
      )
    : '';
  const activeInitialMmr = activePlStats?.initial_mmr ?? 0;
  const activeHasMmr = activeInitialMmr > 0 || activeCurrentMmr > 0;
  const activeMmrSummary =
    activePlStats && activePlStats.matches_played > 0
      ? activeInitialMmr > 0 && activeCurrentMmr > 0
        ? `${formatRecord(activePlStats.wins, activePlStats.losses)} · ${formatMmr(activeInitialMmr)}→${formatMmr(activeCurrentMmr)} MMR`
        : activeCurrentMmr > 0
        ? `${formatRecord(activePlStats.wins, activePlStats.losses)} · ${formatMmr(activeCurrentMmr)} MMR`
        : activeInitialMmr > 0
        ? `${formatRecord(activePlStats.wins, activePlStats.losses)} · ${formatMmr(activeInitialMmr)} MMR`
        : `${formatRecord(activePlStats.wins, activePlStats.losses)} · UNRANKED`
      : activeCurrentMmr > 0
      ? `${formatMmr(activeCurrentMmr)} MMR · FIRST MATCH IN MODE`
      : 'UNRANKED · FIRST MATCH IN MODE';

  const totalMatches = session.total_matches ?? session.matches?.length ?? 0;
  const totalWins = session.total_wins ?? summary.wins;
  const totalLosses = session.total_losses ?? summary.losses;
  const winPct = formatPct(totalWins, totalLosses);
  const elapsed = session.started_at ? formatElapsed(session.started_at) : session.uptime || '—';

  const sessionLowFives =
    session.total_low_fives ??
    (session.matches ?? []).reduce((acc, m) => acc + (m.low_fives || 0), 0);
  const sessionHighFives =
    session.total_high_fives ??
    (session.matches ?? []).reduce((acc, m) => acc + (m.high_fives || 0), 0);

  const displayRows: LiveSessionMemberRow[] = useMemo(() => {
    const out: LiveSessionMemberRow[] = [];
    if (partySummary.localRow && (partySummary.completedMatches > 0 || partySummary.hasParty)) {
      out.push(partySummary.localRow);
    }
    out.push(...partySummary.partyTeammates);
    return out;
  }, [partySummary]);

  const activePartyCount = useMemo(
    () =>
      partySummary.partyTeammates.filter(
        (row) => row.isInCurrentMatch || row.wasInConcludedMatch,
      ).length,
    [partySummary.partyTeammates],
  );
  const earlierPartyCount = partySummary.partyTeammates.length - activePartyCount;
  const partyHeaderTitle = !partySummary.hasParty
    ? '◆ YOUR SESSION STATS'
    : activePartyCount > 0
    ? earlierPartyCount > 0
      ? `◆ PARTY SESSION STATS · YOU + ${activePartyCount} IN PARTY · ${earlierPartyCount} EARLIER`
      : `◆ PARTY SESSION STATS · YOU + ${activePartyCount} IN PARTY`
    : `◆ PARTY SESSION STATS · ${earlierPartyCount} EARLIER`;

  const showAvgPrimary = primaryMode === 'avg';

  const renderStatCell = (
    avgVal: number,
    totVal: number,
    decimals: number,
    colorClass: string,
    games: number,
  ) => {
    if (games === 0) {
      return (
        <div className="text-right t-font-mono text-faint">
          <div className="text-base font-bold leading-tight">—</div>
        </div>
      );
    }
    const primary = showAvgPrimary
      ? formatStatPrimary(avgVal, true, decimals)
      : formatStatPrimary(totVal, false, 0);
    const secondary = showAvgPrimary
      ? `${Math.round(totVal)}`
      : `${formatStatPrimary(avgVal, true, decimals)}/G`;
    const isZero = totVal === 0;

    return (
      <div
        className="text-right t-font-mono tabular-nums leading-tight"
        title={
          showAvgPrimary
            ? `Per-game avg: ${primary} · Session total: ${Math.round(totVal)}`
            : `Session total: ${Math.round(totVal)} · Per-game avg: ${formatStatPrimary(avgVal, true, decimals)}`
        }
      >
        <div className={`text-base font-extrabold ${isZero ? 'text-faint' : colorClass}`}>
          {primary}
        </div>
        <div className="text-[11px] font-semibold text-muted">{secondary}</div>
      </div>
    );
  };

  const playlistChips = useMemo(() => {
    const hasActiveInList = playlistItems.some((item) => item.playlistId === activePlaylistId);
    const ordered = [...playlistItems].sort((a, b) => {
      if (a.playlistId === activePlaylistId) return -1;
      if (b.playlistId === activePlaylistId) return 1;
      return 0;
    });
    if (!hasActiveInList && activePlaylistId > 0) {
      ordered.unshift({
        playlistId: activePlaylistId,
        filterKey: String(activePlaylistId),
        label: activePlLabels.name,
        shortLabel: activePlLabels.short,
        wins: activePlStats?.wins ?? 0,
        losses: activePlStats?.losses ?? 0,
        matches: activePlStats?.matches_played ?? 0,
        currentMmr: activeCurrentMmr,
        netMmr: activePlStats?.mmr_delta ?? 0,
        winPct: formatPct(activePlStats?.wins ?? 0, activePlStats?.losses ?? 0),
      });
    }
    return ordered;
  }, [playlistItems, activePlaylistId, activePlLabels.name, activePlLabels.short, activePlStats, activeCurrentMmr]);

  const goalDiff = summary.goalsFor - summary.goalsAgainst;

  return (
    <section
      data-testid="live-session-panel"
      aria-label="Current session summary"
      className="flex flex-col gap-3 font-display"
    >
      {/* Header Row */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <SectionLabel>CURRENT SESSION · {elapsed}</SectionLabel>
        <div className="flex flex-wrap items-center gap-2.5">
          <FivesCountBadges lowFives={sessionLowFives} highFives={sessionHighFives} compact />
          <GhostButton
            tone="ink"
            data-testid="live-view-full-session-btn"
            onClick={onShowSession}
          >
            VIEW FULL SESSION →
          </GhostButton>
        </div>
      </div>

      {/* Compact 4-Tile Session Overview Strip */}
      <div
        data-testid="live-session-overview"
        className="grid grid-cols-2 lg:grid-cols-4 surface-plaque border border-outline t-radius"
      >
        {/* Tile 1: Overall Session Record */}
        <div
          data-kpi="live-session-record"
          className="flex flex-col justify-between gap-1 px-4 py-3 border-r border-b lg:border-b-0 border-line min-w-0"
        >
          <span className={`${PANEL_LABEL} text-xs`}>SESSION RECORD</span>
          <div className="flex items-baseline gap-2">
            <span className="t-font-display font-extrabold text-3xl leading-none t-text-strong">
              {totalWins + totalLosses > 0 ? formatRecord(totalWins, totalLosses) : '0–0'}
            </span>
            {totalWins + totalLosses > 0 && (
              <RecordCells wins={totalWins} losses={totalLosses} cellClass="w-2 h-3" />
            )}
          </div>
          <span className="text-xs font-semibold tracking-wider text-muted uppercase">
            {totalMatches > 0
              ? `${winPct ? `${winPct} WIN RATE · ` : ''}${totalMatches} ${totalMatches === 1 ? 'MATCH' : 'MATCHES'}`
              : 'MATCH #1 IN PROGRESS'}
          </span>
        </div>

        {/* Tile 2: Highlighted Active Match Playlist MMR & Rank */}
        <div
          data-kpi="live-session-active-playlist"
          className="flex flex-col justify-between gap-1 px-4 py-3 border-b lg:border-b-0 lg:border-r border-line border-t-[3px] border-t-blue-ink min-w-0"
        >
          <div className="flex items-center justify-between gap-1.5 min-w-0">
            <span className={`${PANEL_LABEL} text-xs truncate`}>{activePlLabels.mode}</span>
            <span className="px-1.5 py-0.5 text-[10px] t-font-mono font-extrabold uppercase cartouche-carry shrink-0">
              LIVE MODE
            </span>
          </div>
          <div className="flex items-baseline gap-2">
            {activePlStats &&
            activePlStats.matches_played > 0 &&
            (activeHasMmr || activePlStats.mmr_delta !== 0) ? (
              <span className={`t-font-mono font-extrabold text-3xl leading-none ${deltaInk(activePlStats.mmr_delta)}`}>
                {formatSigned(activePlStats.mmr_delta)}
              </span>
            ) : (
              <span className={`t-font-mono font-extrabold text-3xl leading-none ${activeCurrentMmr > 0 ? STAT_LABEL_CLASS.mmr : 'text-faint'}`}>
                {activeCurrentMmr > 0 ? formatMmr(activeCurrentMmr) : '—'}
              </span>
            )}
            {activeRankText && activeRankText !== 'UNRANKED' && (
              <span className={`text-xs font-extrabold uppercase tracking-wider ${STAT_LABEL_CLASS.rank}`}>
                {activeRankText}
              </span>
            )}
          </div>
          <span className="text-xs font-semibold tracking-wider text-muted uppercase truncate">
            {activeMmrSummary}
          </span>
        </div>

        {/* Tile 3: Goal Differential */}
        <div
          data-kpi="live-session-goal-diff"
          className="flex flex-col justify-between gap-1 px-4 py-3 border-r border-line min-w-0"
        >
          <span className={`${PANEL_LABEL} text-xs`}>GOAL DIFF</span>
          <span
            className={`t-font-mono font-extrabold text-3xl leading-none ${
              totalMatches > 0 ? deltaInk(goalDiff) : 'text-faint'
            }`}
          >
            {totalMatches > 0 ? formatSigned(goalDiff) : '—'}
          </span>
          <span className="text-xs font-semibold tracking-wider text-muted uppercase">
            {totalMatches > 0
              ? `${summary.goalsFor} FOR · ${summary.goalsAgainst} AGAINST`
              : 'NO COMPLETED MATCHES YET'}
          </span>
        </div>

        {/* Tile 4: Streak & Session Duration */}
        <div
          data-kpi="live-session-streak"
          className="flex flex-col justify-between gap-1 px-4 py-3 min-w-0"
        >
          <span className={`${PANEL_LABEL} text-xs`}>STREAK · DURATION</span>
          <span
            className={`t-font-display font-extrabold text-3xl leading-none ${
              summary.streakType === 'W'
                ? 'text-win'
                : summary.streakType === 'L'
                ? 'text-loss'
                : 'text-faint'
            }`}
          >
            {summary.streakType ? `${summary.streakType}${summary.streakCount}` : '—'}
          </span>
          <span className="text-xs font-semibold tracking-wider text-muted uppercase truncate">
            {totalMatches > 0
              ? `BEST W${summary.bestWinStreak} · HIGH ${summary.highScore} · ${elapsed}`
              : `SESSION ACTIVE · ${elapsed}`}
          </span>
        </div>
      </div>

      {/* Playlist MMR & Rank Breakdown Chips (Highlighting Active Match Playlist) */}
      {playlistChips.length > 0 && (
        <div
          data-testid="live-session-playlists"
          className="flex flex-wrap items-center gap-2"
        >
          {playlistChips.map((item) => {
            const isActive = item.playlistId === activePlaylistId;
            const rankInfo = resolveLocalLiveRank(liveMatch, item.playlistId, session.local_ranks);
            const rankBadge = rankInfo
              ? shortRank(rankInfo.rank_name, rankInfo.division, rankInfo.short_rank, rankInfo.tier)
              : '';
            const plFull = session.playlists?.[String(item.playlistId)];
            const initialMmr = plFull?.initial_mmr ?? 0;

            return (
              <div
                key={item.playlistId}
                data-testid={`live-session-playlist-${item.playlistId}`}
                data-active-playlist={isActive ? 'true' : 'false'}
                className={`px-3 py-1.5 surface-plaque border t-radius flex flex-wrap items-center gap-2 text-xs font-bold uppercase tracking-wider ${
                  isActive ? 'border-blue-ink t-border-blue' : 'border-line'
                }`}
              >
                {isActive && (
                  <span className="inline-block w-1.5 h-1.5 rounded-full bg-blue-ink shrink-0" aria-hidden="true" />
                )}
                <span className={isActive ? 't-text-strong font-extrabold' : 'text-ink-2'}>
                  {item.label}
                </span>
                {rankBadge && rankBadge !== 'UNRANKED' && (
                  <span className={`t-font-mono ${STAT_LABEL_CLASS.rank}`}>{rankBadge}</span>
                )}
                <span className="t-font-mono text-muted">
                  {item.matches > 0 ? formatRecord(item.wins, item.losses) : '0–0'}
                </span>
                {item.currentMmr > 0 && (
                  <span className="t-font-mono text-muted">
                    {initialMmr > 0 && item.matches > 0 ? `${formatMmr(initialMmr)}→` : ''}
                    <strong className={STAT_LABEL_CLASS.mmr}>{formatMmr(item.currentMmr)}</strong>
                  </span>
                )}
                {item.matches > 0 && (
                  <span className={`t-font-mono font-extrabold ${deltaInk(item.netMmr)}`}>
                    {formatSigned(item.netMmr)}
                  </span>
                )}
              </div>
            );
          })}
        </div>
      )}

      {/* Session Player & Party Teammate Stats Comparison Table */}
      <div
        data-testid="live-session-party-section"
        className="surface-plaque border border-outline t-radius overflow-hidden"
      >
        <div className="surface-card-header px-4 py-2 border-b border-line flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <span className="t-font-display font-extrabold text-xs uppercase tracking-widest t-text-strong">
              {partyHeaderTitle}
            </span>
            {partySummary.hasParty && (
              <span
                data-testid="party-active-badge"
                className={`px-2 py-0.5 text-[11px] t-font-mono font-extrabold uppercase tracking-wider ${
                  activePartyCount > 0 ? 'cartouche-celadon' : 'cartouche-mono text-muted'
                }`}
              >
                {activePartyCount > 0 ? `IN PARTY (${activePartyCount + 1})` : 'SESSION PARTY'}
              </span>
            )}
          </div>

          {displayRows.length > 0 && (
            <div className="flex items-center gap-2">
              <button
                type="button"
                data-testid="live-session-stat-mode-toggle"
                onClick={() => setPrimaryMode((prev) => (prev === 'avg' ? 'total' : 'avg'))}
                className="px-2 py-0.5 text-[11px] t-font-mono font-bold uppercase tracking-wider cartouche-mono hover:border-ink cursor-pointer transition-colors"
                title="Switch primary emphasis between per-game averages and cumulative session totals"
              >
                {showAvgPrimary ? 'AVG/G · TOT BELOW' : 'TOTAL · AVG/G BELOW'}
              </button>
            </div>
          )}
        </div>

        {displayRows.length === 0 ? (
          <div
            data-testid="live-session-first-match-note"
            className="px-4 py-3 text-xs font-bold uppercase tracking-wider text-muted"
          >
            FIRST MATCH OF SESSION IN PROGRESS · PER-GAME AVERAGES &amp; TOTALS POPULATE AFTER FULL TIME
          </div>
        ) : (
          <div
            role="region"
            aria-label="Session and party teammate stats"
            tabIndex={0}
            className="overflow-x-auto"
          >
            <div className="min-w-[740px]">
              {/* Column Header */}
              <div
                className="grid gap-x-2.5 px-4 py-1.5 border-b border-line text-xs font-bold uppercase tracking-wider text-muted"
                style={{ gridTemplateColumns: PARTY_TABLE_GRID }}
              >
                <span>PLAYER</span>
                <span className={`text-right ${STAT_LABEL_CLASS.games}`}>GAMES · W–L</span>
                <span className={`pl-1 ${STAT_LABEL_CLASS.rank}`}>RANK · MMR</span>
                <span className={`text-right ${STAT_LABEL_CLASS.score}`}>
                  {showAvgPrimary ? 'PTS/G' : 'PTS'}
                </span>
                <span className={`text-right ${STAT_LABEL_CLASS.goals}`}>
                  {showAvgPrimary ? 'G/G' : 'G'}
                </span>
                <span className={`text-right ${STAT_LABEL_CLASS.assists}`}>
                  {showAvgPrimary ? 'A/G' : 'A'}
                </span>
                <span className={`text-right ${STAT_LABEL_CLASS.saves}`}>
                  {showAvgPrimary ? 'SV/G' : 'SV'}
                </span>
                <span className={`text-right ${STAT_LABEL_CLASS.shots}`}>
                  {showAvgPrimary ? 'SH/G' : 'SH'}
                </span>
                <span className={`text-right ${STAT_LABEL_CLASS.demos}`}>
                  {showAvgPrimary ? 'D/G' : 'D'}
                </span>
              </div>

              {/* Player Rows (Local Player + Party Teammates) */}
              {displayRows.map((row, idx) => {
                const formattedRank = row.rank
                  ? shortRank(row.rank.rank_name, row.rank.division, row.rank.short_rank, row.rank.tier)
                  : '';
                const hasRank = Boolean(formattedRank && formattedRank !== 'UNRANKED');
                const canClick = Boolean(onInspectPlayer && row.playerId && row.playerId !== 'local');

                return (
                  <div
                    key={`${row.isLocal ? 'local' : 'party'}-${row.playerId}-${idx}`}
                    data-testid={row.isLocal ? 'session-row-local' : 'session-row-party'}
                    data-player-id={row.playerId}
                    className={`grid gap-x-2.5 px-4 py-2 items-center t-hover-panel ${
                      idx > 0 ? 'border-t border-line' : ''
                    } ${!row.isLocal && !row.isInCurrentMatch && !row.wasInConcludedMatch ? 'opacity-80' : ''}`}
                    style={{ gridTemplateColumns: PARTY_TABLE_GRID }}
                  >
                    {/* Player Identity (Line 1: Name + Fives; Line 2: Role/Party Status) */}
                    <div className="flex flex-col gap-1 min-w-0">
                      <div className="flex items-center gap-1.5 min-w-0">
                        {platformDisplay === 'icon' && row.platform && (
                          <PlatformBadge
                            platform={row.platform}
                            size="xs"
                            className="text-muted shrink-0"
                          />
                        )}
                        {canClick ? (
                          <button
                            type="button"
                            onClick={() => onInspectPlayer?.(row.playerId, row.isLocal ? 'You' : row.name)}
                            title={`Open player dossier for ${row.name}`}
                            className={`font-extrabold text-base uppercase tracking-wider truncate hover:underline text-left cursor-pointer min-w-0 ${
                              row.isLocal ? 'text-blue-ink' : 't-text-strong'
                            }`}
                          >
                            {row.name}
                          </button>
                        ) : (
                          <span
                            className={`font-extrabold text-base uppercase tracking-wider truncate min-w-0 ${
                              row.isLocal ? 'text-blue-ink' : 't-text-strong'
                            }`}
                          >
                            {row.name}
                          </span>
                        )}
                        {platformDisplay === 'name' && row.platform && (
                          <PlatformBadge
                            platform={row.platform}
                            size="xs"
                            className="text-muted text-[10px] t-font-mono tracking-wider shrink-0"
                          />
                        )}
                        <FivesCountBadges lowFives={row.lowFives} highFives={row.highFives} compact />
                      </div>

                      <div className="flex flex-wrap items-center gap-1.5">
                        {row.isLocal ? (
                          <span className="px-1.5 py-0.5 text-[10px] leading-tight t-font-mono font-extrabold uppercase cartouche-mono shrink-0">
                            YOU
                          </span>
                        ) : row.isInCurrentMatch || row.wasInConcludedMatch ? (
                          <>
                            <span
                              data-testid="badge-in-party"
                              className="px-1.5 py-0.5 text-[10px] leading-tight t-font-mono font-extrabold uppercase cartouche-carry shrink-0"
                            >
                              IN PARTY
                            </span>
                            {row.isInCurrentMatch ? (
                              <span
                                data-testid="badge-in-game"
                                className="px-1.5 py-0.5 text-[10px] leading-tight t-font-mono font-extrabold uppercase cartouche-celadon shrink-0"
                              >
                                IN GAME
                              </span>
                            ) : (
                              <span
                                data-testid="badge-last-match"
                                className="px-1.5 py-0.5 text-[10px] leading-tight t-font-mono font-extrabold uppercase cartouche-celadon shrink-0"
                              >
                                LAST MATCH
                              </span>
                            )}
                          </>
                        ) : (
                          <span
                            data-testid="badge-earlier-session"
                            className="px-1.5 py-0.5 text-[10px] leading-tight t-font-mono font-bold uppercase cartouche-mono text-muted shrink-0"
                          >
                            EARLIER PARTY
                          </span>
                        )}
                      </div>
                    </div>

                    {/* Games Together & W–L */}
                    <div className="text-right t-font-mono tabular-nums leading-tight">
                      <div className={`text-sm font-extrabold ${recordInk(row.wins, row.losses)}`}>
                        {row.games}G · {formatRecord(row.wins, row.losses)}
                      </div>
                      <div className="text-[11px] font-semibold text-muted">
                        {row.games > 0 ? `${Math.round(row.winRate)}%` : '—'}
                        {!row.isLocal && row.isInCurrentMatch ? ' · +LIVE' : ''}
                      </div>
                    </div>

                    {/* Rank & MMR */}
                    <div className="pl-1 leading-tight min-w-0">
                      <div
                        className={`text-xs font-extrabold uppercase tracking-wider truncate ${
                          hasRank ? STAT_LABEL_CLASS.rank : 'text-faint'
                        }`}
                      >
                        {hasRank ? formattedRank : 'UNRANKED'}
                      </div>
                      <div
                        className={`text-[11px] t-font-mono font-bold ${
                          row.rank?.mmr ? STAT_LABEL_CLASS.mmr : 'text-faint'
                        }`}
                      >
                        {row.rank?.mmr ? `${formatMmr(row.rank.mmr)} MMR` : '—'}
                      </div>
                    </div>

                    {/* Stat Columns (Avg/G + Total) */}
                    {renderStatCell(row.avgScore, row.score, 0, STAT_LABEL_CLASS.score, row.games)}
                    {renderStatCell(row.avgGoals, row.goals, 1, STAT_LABEL_CLASS.goals, row.games)}
                    {renderStatCell(row.avgAssists, row.assists, 1, STAT_LABEL_CLASS.assists, row.games)}
                    {renderStatCell(row.avgSaves, row.saves, 1, STAT_LABEL_CLASS.saves, row.games)}
                    {renderStatCell(row.avgShots, row.shots, 1, STAT_LABEL_CLASS.shots, row.games)}
                    {renderStatCell(row.avgDemos, row.demos, 1, STAT_LABEL_CLASS.demos, row.games)}
                  </div>
                );
              })}
            </div>
          </div>
        )}
      </div>
    </section>
  );
};
