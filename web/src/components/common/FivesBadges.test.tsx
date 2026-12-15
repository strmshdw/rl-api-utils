// @vitest-environment happy-dom
import React, { useEffect } from 'react';
import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import { act } from 'react';
import { cleanup, clickText, flush, mount } from '../../test/dom';
import type {
  FivesEvent,
  HistoricalMatchRecord,
  PlayerDetailResponse,
  PlayerSummary,
  SessionResponse,
} from '../../types/api';
import { DashboardProvider } from '../../context/DashboardContext';
import { filterSessionByPlaylist } from '../../utils/broadcast';
import { SAMPLE_SESSION_RESPONSE } from '../../utils/sampleData';
import {
  FivesCountBadges,
  FivesEventChip,
  computeFivesSeekSeconds,
  formatReplayTimestamp,
  matchFivesOf,
  playerFivesOf,
} from './FivesBadges';
import { HistoricalMatchDetailModal } from '../historical/HistoricalMatchDetailModal';
import { HistoryRow } from '../historical/HistoryRow';
import { SessionView } from '../session/SessionView';
import { PlayersView } from '../players/PlayersView';
import { PlayerDossierView } from '../players/PlayerDossierView';
import { IdleStateView } from '../live/IdleStateView';
import type { ReplayViewerStageProps } from '../replay/ReplayViewerStage';

let lastStageProps: ReplayViewerStageProps | null = null;
let autoEmitFivesOnLoad:
  | {
      matchGuid: string;
      fromServerBacked: boolean;
      lowFives: number;
      highFives: number;
      events: FivesEvent[];
    }
  | null = null;

vi.mock('../replay/ReplayViewerStage', () => {
  const MockStage: React.FC<ReplayViewerStageProps> = (props) => {
    lastStageProps = props;

    useEffect(() => {
      const host = document.createElement('div');
      const shadow = host.attachShadow({ mode: 'open' });
      const fakeViewer = {
        isDisposed: () => false,
        stage: { canvas: document.createElement('canvas') },
        pipeline: { store: {}, getReport: () => ({}), getPlaybackState: () => ({ currentTime: 0 }) },
        ui: { stageEl: document.createElement('div'), hotkeys: { getBindings: () => [] } },
      };
      props.onViewerReady(fakeViewer as never, shadow, 'rapier');
    }, []);

    useEffect(() => {
      if (!props.loadInput) return;
      if (autoEmitFivesOnLoad) {
        props.onFivesExtracted?.({
          matchGuid: autoEmitFivesOnLoad.matchGuid,
          fromServerBacked: autoEmitFivesOnLoad.fromServerBacked,
          hasFives: autoEmitFivesOnLoad.lowFives > 0 || autoEmitFivesOnLoad.highFives > 0,
          payload: {
            players: [
              {
                player_id: 'steam_xb',
                player_name: 'XanderBrendon',
                team: 1,
                low_fives: autoEmitFivesOnLoad.lowFives,
                high_fives: autoEmitFivesOnLoad.highFives,
              },
            ],
            events: autoEmitFivesOnLoad.events,
          },
        });
      }
      props.onReplayLoaded?.();
    }, [props.loadInput]);

    return (
      <div
        data-testid="mock-fives-stage"
        data-seek-seconds={props.seekRequest ? String(props.seekRequest.seconds) : ''}
        data-seek-seq={props.seekRequest ? String(props.seekRequest.seq) : ''}
      />
    );
  };
  return { default: MockStage };
});

const SAMPLE_EVENTS: FivesEvent[] = [
  {
    type: 'low_five',
    timestamp_seconds: 76.105,
    frame: 1220,
    player_name: 'XanderBrendon',
    player_id: 'steam_xb',
    team: 1,
  },
  {
    type: 'high_five',
    timestamp_seconds: 211.096,
    frame: 3685,
    player_name: 'Strmshdw',
    player_id: 'epic_me',
    team: 0,
  },
];

const FIVES_MATCH: HistoricalMatchRecord = {
  match_guid: 'fives-match-guid-1',
  record_start_timestamp: 1733800000,
  map_name: 'DFH Stadium',
  playlist: 11,
  replay_url: '',
  download_status: 'DOWNLOADED',
  local_file_path: 'replays/fives.replay',
  upload_status: 'UPLOADED',
  ballchasing_id: 'bc-fives-1',
  ballchasing_url: 'https://ballchasing.com/replay/bc-fives-1',
  retry_count: 0,
  last_error: '',
  blue_score: 3,
  orange_score: 4,
  winner_team: 1,
  replay_stats_json: '',
  created_at: '2026-12-10T12:00:00Z',
  updated_at: '2026-12-10T12:05:00Z',
  low_fives: 2,
  high_fives: 1,
  fives_parsed: true,
  fives_events: SAMPLE_EVENTS,
  stats: {
    match_guid: 'fives-match-guid-1',
    map_name: 'DFH Stadium',
    playlist: 11,
    blue_score: 3,
    orange_score: 4,
    winner_team: 1,
    duration: 312,
    overtime: false,
    date: '2026-12-10T12:00:00Z',
    low_fives: 2,
    high_fives: 1,
    fives_parsed: true,
    fives_events: SAMPLE_EVENTS,
    players: [
      {
        name: 'Strmshdw',
        platform: 'Epic',
        online_id: 'epic_me',
        team: 0,
        score: 520,
        goals: 2,
        assists: 1,
        saves: 2,
        shots: 5,
        demos: 1,
        low_fives: 0,
        high_fives: 1,
        boost: { bpm: 440 },
      },
      {
        name: 'XanderBrendon',
        platform: 'Steam',
        online_id: 'steam_xb',
        team: 1,
        score: 610,
        goals: 3,
        assists: 1,
        saves: 1,
        shots: 6,
        demos: 0,
        low_fives: 2,
        high_fives: 0,
        boost: { bpm: 410 },
      },
    ],
  },
};

describe('FivesBadges & Low/High Fives UI Integration', () => {
  beforeEach(() => {
    lastStageProps = null;
    autoEmitFivesOnLoad = null;
    localStorage.clear();
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it('formats replay timestamps, computes clamped 1.5s lead-in seek targets, and resolves player/match fives defensively', () => {
    expect(formatReplayTimestamp(0)).toBe('0:00');
    expect(formatReplayTimestamp(76.105)).toBe('1:16');
    expect(formatReplayTimestamp(211.096)).toBe('3:31');
    expect(computeFivesSeekSeconds(76.105)).toBe(74.605);
    expect(computeFivesSeekSeconds(0.8)).toBe(0);

    expect(playerFivesOf({ core: { low_fives: 3, high_fives: 1 } })).toEqual({
      lowFives: 3,
      highFives: 1,
    });
    expect(matchFivesOf(FIVES_MATCH)).toMatchObject({
      lowFives: 2,
      highFives: 1,
      fivesParsed: true,
    });
    expect(matchFivesOf({ fives_events: SAMPLE_EVENTS })).toMatchObject({
      lowFives: 1,
      highFives: 1,
      fivesParsed: true,
    });
  });

  it('hides FivesCountBadges when counts are 0 and renders celadon/gold cartouche pills when > 0', async () => {
    const empty = await mount(<FivesCountBadges lowFives={0} highFives={0} />);
    expect(empty.container.querySelector('[data-testid="fives-count-badges"]')).toBeNull();
    empty.unmount();

    const populated = await mount(<FivesCountBadges lowFives={2} highFives={1} compact />);
    const lf = populated.container.querySelector('[data-testid="fives-badge-lf"]')!;
    const hf = populated.container.querySelector('[data-testid="fives-badge-hf"]')!;
    expect(lf.textContent).toBe('LF 2');
    expect(lf.className).toContain('cartouche-celadon');
    expect(hf.textContent).toBe('HF 1');
    expect(hf.className).toContain('cartouche-gold');

    const onJump = vi.fn();
    populated.unmount();
    const chip = await mount(
      <FivesEventChip event={SAMPLE_EVENTS[0]} displayName="XanderBrendon" onJump={onJump} />,
    );
    const btn = chip.container.querySelector<HTMLButtonElement>('[data-testid="fives-event-chip-low_five"]')!;
    expect(btn.textContent).toContain('LOW FIVE');
    expect(btn.textContent).toContain('1:16');
    expect(btn.textContent).toContain('XanderBrendon');
    await act(async () => btn.click());
    expect(onJump).toHaveBeenCalledWith(74.605, SAMPLE_EVENTS[0]);
  });

  it('renders LF/HF columns + clickable celebration chips in Match Details and deep-links to 3D Replay at timestamp - 1.5s', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input.toString();
      if (url.endsWith('/replay/status')) {
        return new Response(
          JSON.stringify({
            match_guid: 'fives-match-guid-1',
            available: true,
            source: 'local',
            local_available: true,
            ballchasing_available: false,
            ballchasing_configured: false,
            ballchasing_id: '',
            ballchasing_url: '',
            filename: 'fives.replay',
            size_bytes: 4,
            download_url: '/api/matches/fives-match-guid-1/replay',
            download_status: 'DOWNLOADED',
            upload_status: 'UPLOADED',
            reason: '',
            message: '',
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }
      return new Response(new Uint8Array([1, 2, 3, 4]), {
        status: 200,
        headers: { 'Content-Length': '4', 'X-Replay-Source': 'local' },
      });
    });

    const { container } = await mount(
      <HistoricalMatchDetailModal
        match={FIVES_MATCH}
        onClose={vi.fn()}
        localPlayerIds={new Set(['epic_me'])}
      />,
    );

    // Core scoreboard exposes LF & HF columns with px-2 header alignment matching player rows
    const core = container.querySelector('[role="region"][aria-label="Core match scoreboard"]')!;
    const coreHeaderRow = core.querySelector('.grid')!;
    expect(coreHeaderRow.className).toContain('px-2');
    expect(core.textContent).toContain('LF');
    expect(core.textContent).toContain('HF');

    // Celebration event chips render with local-player name resolution ("You")
    const chipsBox = container.querySelector('[data-testid="match-fives-events"]')!;
    expect(chipsBox).not.toBeNull();
    expect(chipsBox.textContent).toContain('LOW FIVE');
    expect(chipsBox.textContent).toContain('1:16');
    expect(chipsBox.textContent).toContain('XanderBrendon');
    expect(chipsBox.textContent).toContain('HIGH FIVE');
    expect(chipsBox.textContent).toContain('3:31');
    expect(chipsBox.textContent).toContain('You');

    // Clicking the Low Five chip switches to 3D Replay and passes seekRequest = 76.105 - 1.5 = 74.605
    const lfChip = chipsBox.querySelector<HTMLButtonElement>('[data-testid="fives-event-chip-low_five"]')!;
    await act(async () => lfChip.click());
    await flush(30);

    expect(container.querySelector('[data-testid="match-replay-tab"]')).not.toBeNull();
    expect(lastStageProps?.seekRequest).toMatchObject({
      seconds: 74.605,
      seq: 1,
      label: 'LOW FIVE · 1:16',
    });
  });

  it('auto-pushes parsed fives via POST /api/matches/{guid}/fives, refreshes modal state, and skips mismatched local files', async () => {
    const postCalls: Array<{ url: string; body: string }> = [];
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString();
      if (url.endsWith('/fives') && init?.method === 'POST') {
        postCalls.push({ url, body: String(init.body || '') });
        return new Response(
          JSON.stringify({
            status: 'ok',
            match_guid: 'unparsed-guid-9',
            low_fives: 2,
            high_fives: 0,
            fives_parsed: true,
            fives_events: [SAMPLE_EVENTS[0]],
            players_updated: 1,
            match: {
              ...FIVES_MATCH,
              match_guid: 'unparsed-guid-9',
              low_fives: 2,
              high_fives: 0,
              fives_parsed: true,
              fives_events: [SAMPLE_EVENTS[0]],
            },
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }
      if (url.endsWith('/replay/status')) {
        return new Response(
          JSON.stringify({
            match_guid: 'unparsed-guid-9',
            available: true,
            source: 'local',
            local_available: true,
            ballchasing_available: false,
            ballchasing_configured: false,
            ballchasing_id: '',
            ballchasing_url: '',
            filename: 'unparsed.replay',
            size_bytes: 4,
            download_url: '/api/matches/unparsed-guid-9/replay',
            download_status: 'DOWNLOADED',
            upload_status: 'PENDING',
            reason: '',
            message: '',
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }
      return new Response(new Uint8Array([1, 2, 3, 4]), {
        status: 200,
        headers: { 'Content-Length': '4', 'X-Replay-Source': 'local' },
      });
    });

    autoEmitFivesOnLoad = {
      matchGuid: 'unparsed-guid-9',
      fromServerBacked: true,
      lowFives: 2,
      highFives: 0,
      events: [SAMPLE_EVENTS[0]],
    };

    const onMatchUpdated = vi.fn();
    const unparsedMatch: HistoricalMatchRecord = {
      ...FIVES_MATCH,
      match_guid: 'unparsed-guid-9',
      low_fives: 0,
      high_fives: 0,
      fives_parsed: false,
      fives_events: [],
      stats: { ...FIVES_MATCH.stats!, match_guid: 'unparsed-guid-9', low_fives: 0, high_fives: 0, fives_events: [] },
    };

    const { container } = await mount(
      <HistoricalMatchDetailModal
        match={unparsedMatch}
        initialTab="replay"
        onClose={vi.fn()}
        onMatchUpdated={onMatchUpdated}
      />,
    );
    await flush(40);

    expect(postCalls).toHaveLength(1);
    expect(postCalls[0].url).toBe('/api/matches/unparsed-guid-9/fives');
    expect(onMatchUpdated).toHaveBeenCalledTimes(1);

    // Switching back to 1. CORE & MECHANICS immediately shows synced fives chips
    await clickText(container, '1. CORE & MECHANICS');
    expect(container.querySelector('[data-testid="match-fives-events"]')?.textContent).toContain('XanderBrendon');

    // Dropping an unrelated local file with a different match_guid must NOT POST to unparsed-guid-9
    autoEmitFivesOnLoad = {
      matchGuid: 'completely-different-guid',
      fromServerBacked: false,
      lowFives: 5,
      highFives: 3,
      events: SAMPLE_EVENTS,
    };
    await act(async () => {
      lastStageProps?.onFivesExtracted?.({
        matchGuid: 'completely-different-guid',
        fromServerBacked: false,
        hasFives: true,
        payload: { players: [], events: SAMPLE_EVENTS },
      });
    });
    expect(postCalls).toHaveLength(1);
  });

  it('renders celebration pills on HistoryRow, SessionView, IdleStateView, PlayersView, and PlayerDossierView without breaking layout invariants', async () => {
    // 1. HistoryRow preserves ^L3–4 and shows LF/HF pills
    const hist = await mount(
      <HistoryRow
        match={FIVES_MATCH}
        localIds={new Set(['epic_me'])}
        open={false}
        onToggle={vi.fn()}
        onDetail={vi.fn()}
      />,
    );
    const histRow = hist.container.querySelector('[data-testid="history-row"]')!;
    expect(histRow.textContent).toMatch(/^L3–4/);
    expect(histRow.querySelector('[data-testid="fives-badge-lf"]')?.textContent).toBe('LF 2');
    expect(histRow.querySelector('[data-testid="fives-badge-hf"]')?.textContent).toBe('HF 1');
    hist.unmount();

    // 2. SessionView + filterSessionByPlaylist preserve scoped totals and match-row pills
    const fivesSession: SessionResponse = {
      ...SAMPLE_SESSION_RESPONSE,
      total_low_fives: 3,
      total_high_fives: 1,
      matches: SAMPLE_SESSION_RESPONSE.matches.map((m, idx) =>
        idx === 0 ? { ...m, low_fives: 3, high_fives: 1, fives_parsed: true, fives_events: SAMPLE_EVENTS } : m,
      ),
    };
    const scoped2v2 = filterSessionByPlaylist(fivesSession, '11')!;
    expect(scoped2v2.total_low_fives).toBe(3);
    expect(scoped2v2.total_high_fives).toBe(1);

    const sess = await mount(
      <SessionView session={fivesSession} isLoading={false} error={null} onResetSession={vi.fn()} />,
    );
    expect(sess.container.querySelector('[data-testid="session-fives-summary"]')?.textContent).toContain('LF 3');
    expect(sess.container.querySelector('[data-testid="session-fives-summary"]')?.textContent).toContain('HF 1');
    const firstSessRow = sess.container.querySelector('[data-testid="session-match-row"]')!;
    expect(firstSessRow.querySelector('[data-testid="fives-badge-lf"]')?.textContent).toBe('LF 3');
    sess.unmount();

    // 3. IdleStateView LastMatch header shows inline fives badges
    const idle = await mount(
      <DashboardProvider>
        <IdleStateView session={fivesSession} connection="connected" onShowSession={vi.fn()} />
      </DashboardProvider>,
    );
    const lastMatch = idle.container.querySelector('[data-testid="last-match"]')!;
    expect(lastMatch.querySelector('[data-testid="fives-badge-lf"]')?.textContent).toBe('LF 3');
    expect(lastMatch.querySelector('[data-testid="fives-badge-hf"]')?.textContent).toBe('HF 1');
    idle.unmount();

    // 4. PlayersView directory shows FIVES sortable column (sort=fives) & badges
    const playerCalls: string[] = [];
    const mockPlayers: PlayerSummary[] = [
      {
        player_id: 'Steam|XanderBrendon|0',
        platform: 'Steam',
        player_name: 'XanderBrendon',
        ranks_json: '{}',
        first_seen_at: '2026-10-01T00:00:00Z',
        last_seen_at: '2026-12-10T12:00:00Z',
        total_wins_as_teammate: 3,
        total_losses_as_teammate: 1,
        total_wins_as_opponent: 0,
        total_losses_as_opponent: 0,
        total_matches: 4,
        total_low_fives: 5,
        total_high_fives: 2,
      },
    ];
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input.toString();
      playerCalls.push(url);
      if (url.startsWith('/api/players?')) {
        return new Response(JSON.stringify({ players: mockPlayers, total: 1, limit: 24, offset: 0 }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (url.includes('/matches')) {
        return new Response(
          JSON.stringify({
            matches: [
              {
                ...FIVES_MATCH,
                role: 'teammate',
                result: 'victory',
                local_result: 'victory',
                player_stats: {
                  match_guid: FIVES_MATCH.match_guid,
                  player_id: 'Steam|XanderBrendon|0',
                  team_num: 1,
                  is_local: false,
                  score: 610,
                  goals: 3,
                  assists: 1,
                  saves: 1,
                  shots: 6,
                  demos: 0,
                  low_fives: 2,
                  high_fives: 0,
                },
              },
            ],
            total: 1,
            limit: 20,
            offset: 0,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }
      const detail: PlayerDetailResponse = {
        player_id: 'Steam|XanderBrendon|0',
        platform: 'Steam',
        player_name: 'XanderBrendon',
        ranks_json: '{}',
        first_seen_at: '2026-10-01T00:00:00Z',
        last_seen_at: '2026-12-10T12:00:00Z',
        matchups: [],
        total_low_fives: 5,
        total_high_fives: 2,
      };
      return new Response(JSON.stringify(detail), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    });

    const playersView = await mount(
      <DashboardProvider>
        <PlayersView />
      </DashboardProvider>,
    );
    await flush(20);
    const dirRegion = playersView.container.querySelector('[role="region"][aria-label="Players directory"]')!;
    expect(dirRegion.className).toContain('relative');
    const lastTh = dirRegion.querySelector('thead tr th:last-child')!;
    expect(lastTh.className).toContain('relative');
    const pRow = playersView.container.querySelector('[data-testid="player-row"]')!;
    expect(pRow.querySelector('[data-testid="fives-badge-lf"]')?.textContent).toBe('LF 5');
    expect(pRow.querySelector('[data-testid="fives-badge-hf"]')?.textContent).toBe('HF 2');

    await clickText(playersView.container, 'FIVES');
    await flush(20);
    expect(playerCalls.some((u) => u.includes('sort=fives'))).toBe(true);
    playersView.unmount();

    // 5. PlayerDossierView shows career Low/High Five KPI cards and per-match badges
    const dossierView = await mount(
      <DashboardProvider>
        <PlayerDossierView playerId="Steam|XanderBrendon|0" playerName="XanderBrendon" />
      </DashboardProvider>,
    );
    await flush(20);
    expect(dossierView.container.querySelector('[data-testid="dossier-low-fives-value"]')?.textContent).toBe('5');
    expect(dossierView.container.querySelector('[data-testid="dossier-high-fives-value"]')?.textContent).toBe('2');
    expect(
      dossierView.container.querySelector('[data-testid="profile-match-row"] [data-testid="fives-badge-lf"]')?.textContent,
    ).toBe('LF 2');
  });
});
