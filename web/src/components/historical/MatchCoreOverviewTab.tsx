import React from 'react';
import { useDashboard } from '../../context/DashboardContext';
import { FivesEvent, ReplayPlayerStats } from '../../types/api';
import { FivesEventChip, playerFivesOf } from '../common/FivesBadges';
import { PlatformBadge } from '../common/PlatformBadge';
import { MvpChip, SectionLabel } from '../common/ui';
import { formatMmr, onlineIdOf, shortRank } from '../../utils/broadcast';
import { STAT_LABEL_CLASS } from '../../utils/statColors';

interface MatchCoreOverviewTabProps {
  players: ReplayPlayerStats[];
  bluePlayers: ReplayPlayerStats[];
  orangePlayers: ReplayPlayerStats[];
  mvpKey: string | null;
  inspectedPlayerId?: string;
  displayPlayerName: (p: ReplayPlayerStats) => string;
  onPlayerClick?: (playerId: string, playerName?: string) => void;
  fivesEvents?: FivesEvent[];
  onJumpToEvent?: (seekSeconds: number, event: FivesEvent) => void;
}

export const TelemetryPendingBanner: React.FC = () => (
  <div className="p-3.5 bg-panel border-l-4 border-amber-500 text-amber-300 font-bold text-sm tracking-wider uppercase">
    TELEMETRY PENDING · SYNC FROM BALLCHASING TO POPULATE ADVANCED METRICS
  </div>
);

const CORE_GRID_COLS =
  'grid-cols-[minmax(160px,1.5fr)_64px_minmax(96px,0.85fr)_minmax(76px,1.1fr)_repeat(7,minmax(56px,0.9fr))_46px_46px] gap-x-2';

export const MatchCoreOverviewTab: React.FC<MatchCoreOverviewTabProps> = ({
  players,
  bluePlayers,
  orangePlayers,
  mvpKey,
  inspectedPlayerId,
  displayPlayerName,
  onPlayerClick,
  fivesEvents = [],
  onJumpToEvent,
}) => {
  const { platformDisplay } = useDashboard();
  const isInspected = (p: ReplayPlayerStats) => {
    if (!inspectedPlayerId) return false;
    const lower = inspectedPlayerId.toLowerCase();
    const oid = lower.includes('|') ? lower.split('|')[1] : lower;
    return (
      p.online_id?.toLowerCase() === lower ||
      p.online_id?.toLowerCase() === oid ||
      p.name?.toLowerCase() === lower
    );
  };

  const renderCoreTeamSection = (
    teamRows: ReplayPlayerStats[],
    teamLabel: string,
    isBlue: boolean,
  ) => {
    const sum = (fn: (p: ReplayPlayerStats) => number) =>
      teamRows.reduce((acc, p) => acc + fn(p), 0);
    const totPts = sum((p) => p.score || 0);
    const totG = sum((p) => p.goals || 0);
    const totA = sum((p) => p.assists || 0);
    const totSv = sum((p) => p.saves || 0);
    const totSh = sum((p) => p.shots || 0);
    const totD = sum((p) => p.demo?.inflicted ?? p.demos ?? 0);
    const totTk = sum((p) => p.demo?.taken ?? 0);
    const totLf = sum((p) => playerFivesOf(p).lowFives);
    const totHf = sum((p) => playerFivesOf(p).highFives);
    const shPct = totSh > 0 ? Math.round((totG / totSh) * 100) : 0;

    return (
      <div data-testid={isBlue ? 'box-score-blue' : 'box-score-orange'}>
        {teamRows.map((p, i) => {
          const pShPct =
            (p.shots || 0) > 0 ? Math.round(((p.goals || 0) / p.shots) * 100) : 0;
          const pKey = p.online_id && p.online_id !== '0' ? p.online_id : p.name;
          const isMvp = mvpKey !== null && (p.online_id === mvpKey || p.name === mvpKey);
          const inspected = isInspected(p);
          const demosInflicted = p.demo?.inflicted ?? p.demos ?? 0;
          const demosTaken = p.demo?.taken ?? 0;
          const { lowFives, highFives } = playerFivesOf(p);
          const rawRankLabel = shortRank(
            p.rank_name || p.rank?.name || p.short_rank || p.rank?.short_rank,
            p.division ?? p.rank?.division,
            p.short_rank || p.rank?.short_rank,
            p.tier ?? p.rank?.tier,
          );
          const isUnranked =
            !rawRankLabel ||
            rawRankLabel === '—' ||
            rawRankLabel.toUpperCase() === 'UNRANKED';
          const rankLabel = isUnranked ? '—' : rawRankLabel;

          return (
            <div
              key={`${pKey}-${i}`}
              className={`grid ${CORE_GRID_COLS} py-2.5 px-2 border-b t-border border-line text-base font-extrabold t-panel-hover hover:bg-panel-hover t-font-mono items-center ${
                inspected ? 'bg-panel-hover' : ''
              }`}
            >
              <div className="flex items-center gap-2 min-w-0 font-sans font-extrabold">
                {platformDisplay === 'icon' && (p.platform || p.is_bot) && (
                  <PlatformBadge
                    platform={p.platform}
                    isBot={p.is_bot}
                    size="sm"
                    className="text-muted shrink-0"
                  />
                )}
                <button
                  type="button"
                  onClick={() => onPlayerClick?.(pKey, p.name)}
                  className={`truncate text-left hover:underline cursor-pointer uppercase ${
                    isBlue ? 't-text-blue text-blue-ink' : 't-text-orange text-orange-ink'
                  }`}
                >
                  {displayPlayerName(p)}
                </button>
                {platformDisplay === 'name' && (p.platform || p.is_bot) && (
                  <PlatformBadge
                    platform={p.platform}
                    isBot={p.is_bot}
                    size="sm"
                    className="text-muted text-[11px] t-font-mono tracking-wider shrink-0"
                  />
                )}
                {isMvp && <MvpChip />}
              </div>
              <span className={`text-right ${p.mmr ? STAT_LABEL_CLASS.mmr : 'text-faint'}`}>{formatMmr(p.mmr)}</span>
              <span
                title={isUnranked ? 'Unranked' : rankLabel}
                className={`pl-2 text-sm truncate ${!isUnranked ? STAT_LABEL_CLASS.rank : 'text-faint'}`}
              >
                {rankLabel}
              </span>
              <span className={`text-right ${STAT_LABEL_CLASS.score}`}>{p.score || 0}</span>
              <span className={`text-right ${p.goals ? STAT_LABEL_CLASS.goals : 'text-faint'}`}>{p.goals || 0}</span>
              <span className={`text-right ${p.assists ? STAT_LABEL_CLASS.assists : 'text-faint'}`}>{p.assists || 0}</span>
              <span className={`text-right ${p.saves ? STAT_LABEL_CLASS.saves : 'text-faint'}`}>{p.saves || 0}</span>
              <span className={`text-right ${p.shots ? STAT_LABEL_CLASS.shots : 'text-faint'}`}>{p.shots || 0}</span>
              <span className={`text-right ${pShPct > 0 ? STAT_LABEL_CLASS.shotpct : 'text-faint'}`}>{pShPct}%</span>
              <span className={`text-right ${demosInflicted ? STAT_LABEL_CLASS.demos : 'text-faint'}`}>{demosInflicted}</span>
              <span className={`text-right ${demosTaken ? STAT_LABEL_CLASS.demod : 'text-faint'}`}>{demosTaken}</span>
              <span
                title="Low Fives"
                className={`text-right ${lowFives ? STAT_LABEL_CLASS.boost : 'text-faint'}`}
              >
                {lowFives}
              </span>
              <span
                title="High Fives"
                className={`text-right ${highFives ? STAT_LABEL_CLASS.rank : 'text-faint'}`}
              >
                {highFives}
              </span>
            </div>
          );
        })}
        <div
          className={`grid ${CORE_GRID_COLS} py-2 px-2 t-bg-page bg-page border-b-2 t-border-2 border-line-2 text-base font-extrabold t-font-mono items-center`}
        >
          <span
            className={`font-sans ${
              isBlue ? 't-text-blue text-blue-ink' : 't-text-orange text-orange-ink'
            }`}
          >
            {teamLabel} TOTALS / AVG
          </span>
          <span className="text-right t-text-muted text-muted">—</span>
          <span className="pl-2 t-text-muted text-muted">—</span>
          <span title="Team total" className={`text-right ${STAT_LABEL_CLASS.score}`}>{totPts}</span>
          <span title="Team total" className={`text-right ${STAT_LABEL_CLASS.goals}`}>{totG}</span>
          <span title="Team total" className={`text-right ${STAT_LABEL_CLASS.assists}`}>{totA}</span>
          <span title="Team total" className={`text-right ${STAT_LABEL_CLASS.saves}`}>{totSv}</span>
          <span title="Team total" className={`text-right ${STAT_LABEL_CLASS.shots}`}>{totSh}</span>
          <span title="Team average" className={`text-right ${STAT_LABEL_CLASS.shotpct}`}>{shPct}%</span>
          <span title="Team total" className={`text-right ${STAT_LABEL_CLASS.demos}`}>{totD}</span>
          <span title="Team total" className={`text-right ${STAT_LABEL_CLASS.demod}`}>{totTk}</span>
          <span
            title="Team total Low Fives"
            className={`text-right ${totLf ? STAT_LABEL_CLASS.boost : 'text-faint'}`}
          >
            {totLf}
          </span>
          <span
            title="Team total High Fives"
            className={`text-right ${totHf ? STAT_LABEL_CLASS.rank : 'text-faint'}`}
          >
            {totHf}
          </span>
        </div>
      </div>
    );
  };

  return (
    <div className="p-7 flex flex-col gap-5">
      {players.length === 0 ? (
        <p className="font-semibold text-base tracking-t8 text-muted">
          NO PARSED STATS FOR THIS REPLAY
        </p>
      ) : (
        <div
          role="region"
          aria-label="Core match scoreboard"
          tabIndex={0}
          className="t-bg-panel bg-panel t-border border border-line p-4 overflow-x-auto"
        >
          <div className="min-w-[1000px]">
            <div
              className={`grid ${CORE_GRID_COLS} px-2 text-sm font-extrabold t-text-muted text-muted pb-2 border-b t-border border-line uppercase`}
            >
              <span className="whitespace-nowrap">PLAYER</span>
              <span className={`text-right whitespace-nowrap ${STAT_LABEL_CLASS.mmr}`}>MMR</span>
              <span className={`pl-2 whitespace-nowrap ${STAT_LABEL_CLASS.rank}`}>RANK · DIV</span>
              <span className={`text-right whitespace-nowrap ${STAT_LABEL_CLASS.score}`}>SCORE</span>
              <span className={`text-right whitespace-nowrap ${STAT_LABEL_CLASS.goals}`}>GOALS</span>
              <span className={`text-right whitespace-nowrap ${STAT_LABEL_CLASS.assists}`}>ASSISTS</span>
              <span className={`text-right whitespace-nowrap ${STAT_LABEL_CLASS.saves}`}>SAVES</span>
              <span className={`text-right whitespace-nowrap ${STAT_LABEL_CLASS.shots}`}>SHOTS</span>
              <span className={`text-right whitespace-nowrap ${STAT_LABEL_CLASS.shotpct}`}>SHOT %</span>
              <span className={`text-right whitespace-nowrap ${STAT_LABEL_CLASS.demos}`}>DEMOS</span>
              <span className={`text-right whitespace-nowrap ${STAT_LABEL_CLASS.demod}`}>DEMO&apos;D</span>
              <span className={`text-right whitespace-nowrap ${STAT_LABEL_CLASS.boost}`} title="Low Fives (goal celebration bumps)">
                LF
              </span>
              <span className={`text-right whitespace-nowrap ${STAT_LABEL_CLASS.rank}`} title="High Fives (aerial goal celebrations)">
                HF
              </span>
            </div>
            {renderCoreTeamSection(bluePlayers, 'BLUE TEAM', true)}
            {renderCoreTeamSection(orangePlayers, 'ORANGE TEAM', false)}
          </div>
        </div>
      )}

      {fivesEvents.length > 0 && onJumpToEvent && (
        <div
          data-testid="match-fives-events"
          className="t-bg-panel bg-panel t-border border border-line p-4 flex flex-col gap-2.5"
        >
          <SectionLabel>
            CELEBRATION EVENTS ({fivesEvents.length}) · CLICK TO JUMP IN 3D REPLAY
          </SectionLabel>
          <div className="flex flex-wrap items-center gap-2">
            {fivesEvents.map((ev, idx) => {
              const evOnlineId = onlineIdOf(ev.player_id);
              const evName = (ev.player_name || '').trim().toLowerCase();
              const matched = players.find((p) => {
                const pOnlineId = onlineIdOf(p.online_id);
                return (
                  (Boolean(evOnlineId) && evOnlineId !== '0' && pOnlineId === evOnlineId) ||
                  (Boolean(evName) && p.name.trim().toLowerCase() === evName)
                );
              });
              return (
                <FivesEventChip
                  key={`${ev.type}-${ev.frame}-${ev.player_name}-${idx}`}
                  event={ev}
                  displayName={matched ? displayPlayerName(matched) : ev.player_name}
                  onJump={onJumpToEvent}
                />
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
};
