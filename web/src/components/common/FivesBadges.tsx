import React from 'react';
import type {
  CoreStats,
  FivesEvent,
  HistoricalMatchRecord,
  MatchPlayerRecord,
  PlayerMatchDetail,
  ReplayPlayerStats,
  SessionMatchDetail,
  SessionMatchPlayer,
} from '../../types/api';

/** Lead-in seconds subtracted before a celebration timestamp when jumping to 3D Replay. */
export const FIVES_SEEK_LEAD_IN_SECONDS = 1.5;

export interface MatchFivesSummary {
  lowFives: number;
  highFives: number;
  fivesParsed: boolean;
  events: FivesEvent[];
}

export function formatReplayTimestamp(seconds: number | null | undefined): string {
  if (seconds == null || !Number.isFinite(seconds) || seconds <= 0) return '0:00';
  const total = Math.floor(seconds);
  const mins = Math.floor(total / 60);
  const secs = total % 60;
  return `${mins}:${String(secs).padStart(2, '0')}`;
}

export function computeFivesSeekSeconds(timestampSeconds: number): number {
  if (!Number.isFinite(timestampSeconds) || timestampSeconds <= 0) return 0;
  return Math.max(0, Number((timestampSeconds - FIVES_SEEK_LEAD_IN_SECONDS).toFixed(3)));
}

export function playerFivesOf(
  player?:
    | Pick<ReplayPlayerStats, 'low_fives' | 'high_fives' | 'core'>
    | Pick<SessionMatchPlayer, 'low_fives' | 'high_fives'>
    | Pick<MatchPlayerRecord, 'low_fives' | 'high_fives'>
    | null,
): { lowFives: number; highFives: number } {
  if (!player) return { lowFives: 0, highFives: 0 };
  const core: CoreStats | undefined = 'core' in player ? player.core : undefined;
  const lowFives = Math.max(0, Number(player.low_fives ?? core?.low_fives ?? 0) || 0);
  const highFives = Math.max(0, Number(player.high_fives ?? core?.high_fives ?? 0) || 0);
  return { lowFives, highFives };
}

export function matchFivesOf(
  match?:
    | Partial<Pick<HistoricalMatchRecord, 'low_fives' | 'high_fives' | 'fives_parsed' | 'fives_events' | 'stats'>>
    | Partial<Pick<SessionMatchDetail, 'low_fives' | 'high_fives' | 'fives_parsed' | 'fives_events' | 'players'>>
    | Partial<Pick<PlayerMatchDetail, 'low_fives' | 'high_fives' | 'fives_parsed' | 'fives_events' | 'stats' | 'player_stats'>>
    | null,
): MatchFivesSummary {
  if (!match) {
    return { lowFives: 0, highFives: 0, fivesParsed: false, events: [] };
  }

  const stats = 'stats' in match ? match.stats : undefined;
  const events: FivesEvent[] =
    (match.fives_events && match.fives_events.length > 0
      ? match.fives_events
      : stats?.fives_events) ?? [];
  const fivesParsed = Boolean(match.fives_parsed || stats?.fives_parsed || events.length > 0);

  let lowFives = Math.max(0, Number(match.low_fives ?? stats?.low_fives ?? 0) || 0);
  let highFives = Math.max(0, Number(match.high_fives ?? stats?.high_fives ?? 0) || 0);

  if (lowFives === 0 && highFives === 0) {
    if (stats?.players && stats.players.length > 0) {
      for (const p of stats.players) {
        const pf = playerFivesOf(p);
        lowFives += pf.lowFives;
        highFives += pf.highFives;
      }
    } else if ('players' in match && Array.isArray(match.players)) {
      for (const p of match.players) {
        const pf = playerFivesOf(p);
        lowFives += pf.lowFives;
        highFives += pf.highFives;
      }
    }
  }

  if (events.length > 0) {
    let evLow = 0;
    let evHigh = 0;
    for (const ev of events) {
      if (ev.type === 'high_five') evHigh++;
      else if (ev.type === 'low_five') evLow++;
    }
    if (evLow > lowFives) lowFives = evLow;
    if (evHigh > highFives) highFives = evHigh;
  }

  return { lowFives, highFives, fivesParsed, events };
}

interface FivesCountBadgesProps {
  lowFives?: number;
  highFives?: number;
  compact?: boolean;
  showZero?: boolean;
  className?: string;
}

/**
 * Broadcast-styled celebration count pills for Low Fives (celadon) and High Fives (gold).
 * Uses AA-audited `.cartouche-celadon` and `.cartouche-gold` tokens across all 15 themes.
 * Returns null when both counts are 0 unless `showZero` is true.
 */
export const FivesCountBadges: React.FC<FivesCountBadgesProps> = ({
  lowFives = 0,
  highFives = 0,
  compact = false,
  showZero = false,
  className = '',
}) => {
  const lf = Math.max(0, Math.floor(Number(lowFives) || 0));
  const hf = Math.max(0, Math.floor(Number(highFives) || 0));

  if (!showZero && lf === 0 && hf === 0) return null;

  const sizeClass = compact
    ? 'px-1.5 py-0.5 text-[11px] leading-tight'
    : 'px-2 py-0.5 text-xs leading-tight';

  return (
    <span
      data-testid="fives-count-badges"
      className={`inline-flex items-center gap-1 shrink-0 whitespace-nowrap ${className}`}
    >
      {(hf > 0 || showZero) && (
        <span
          data-testid="fives-badge-hf"
          title={`${hf} High Five${hf === 1 ? '' : 's'} (aerial goal celebration bump)`}
          aria-label={`${hf} High Five${hf === 1 ? '' : 's'}`}
          className={`t-font-mono font-extrabold uppercase tracking-wider t-radius ${sizeClass} ${
            hf > 0 ? 'cartouche-gold' : 'cartouche-mono text-faint'
          }`}
        >
          HF {hf}
        </span>
      )}
      {(lf > 0 || showZero) && (
        <span
          data-testid="fives-badge-lf"
          title={`${lf} Low Five${lf === 1 ? '' : 's'} (goal celebration bump)`}
          aria-label={`${lf} Low Five${lf === 1 ? '' : 's'}`}
          className={`t-font-mono font-extrabold uppercase tracking-wider t-radius ${sizeClass} ${
            lf > 0 ? 'cartouche-celadon' : 'cartouche-mono text-faint'
          }`}
        >
          LF {lf}
        </span>
      )}
    </span>
  );
};

interface FivesEventChipProps {
  event: FivesEvent;
  displayName?: string;
  onJump: (seekSeconds: number, event: FivesEvent) => void;
}

/**
 * Clickable broadcast celebration chip (e.g., `▶ LOW FIVE · 1:16 · XanderBrendon`)
 * that switches to the 3D Replay tab and seeks to `timestamp_seconds - 1.5s`.
 */
export const FivesEventChip: React.FC<FivesEventChipProps> = ({
  event,
  displayName,
  onJump,
}) => {
  const isHigh = event.type === 'high_five';
  const kindLabel = isHigh ? 'HIGH FIVE' : 'LOW FIVE';
  const timeLabel = formatReplayTimestamp(event.timestamp_seconds);
  const nameLabel = displayName || event.player_name || 'UNKNOWN';
  const teamInk =
    event.team === 0 ? 'text-blue-ink' : event.team === 1 ? 'text-orange-ink' : 'text-ink';
  const seekTarget = computeFivesSeekSeconds(event.timestamp_seconds);

  return (
    <button
      type="button"
      data-testid={`fives-event-chip-${event.type}`}
      data-timestamp={String(event.timestamp_seconds)}
      onClick={() => onJump(seekTarget, event)}
      title={`Watch ${kindLabel} by ${nameLabel} at ${timeLabel} in 3D Replay (jumps to ${formatReplayTimestamp(seekTarget)})`}
      className={`inline-flex items-center gap-1.5 px-2.5 py-1 text-xs font-extrabold uppercase tracking-wider t-radius cursor-pointer transition-opacity hover:opacity-85 ${
        isHigh ? 'cartouche-gold' : 'cartouche-celadon'
      }`}
    >
      <span aria-hidden="true">▶</span>
      <span>{kindLabel}</span>
      <span className="opacity-60" aria-hidden="true">·</span>
      <span className="t-font-mono">{timeLabel}</span>
      <span className="opacity-60" aria-hidden="true">·</span>
      <span className={`font-sans ${teamInk}`}>{nameLabel}</span>
    </button>
  );
};
