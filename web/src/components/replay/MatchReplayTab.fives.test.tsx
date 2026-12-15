// @vitest-environment happy-dom
import React, { useEffect } from 'react';
import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import { act } from 'react';
import { cleanup, clickText, flush, mount } from '../../test/dom';
import type { HistoricalMatchRecord } from '../../types/api';
import { HistoricalMatchDetailModal } from '../historical/HistoricalMatchDetailModal';
import type { ReplayViewerStageProps } from './ReplayViewerStage';

let lastStageProps: ReplayViewerStageProps | null = null;

vi.mock('./ReplayViewerStage', () => {
  const MockStage: React.FC<ReplayViewerStageProps> = (props) => {
    lastStageProps = props;
    useEffect(() => {
      const host = document.createElement('div');
      const shadow = host.attachShadow({ mode: 'open' });
      const fakeViewer = {
        isDisposed: () => false,
        stage: {},
        pipeline: { store: {} },
        studio: {},
        ui: { stageEl: document.createElement('div') },
      };
      props.onViewerReady(fakeViewer as never, shadow, 'rapier');
    }, []);
    useEffect(() => {
      if (props.loadInput) props.onReplayLoaded?.();
    }, [props.loadInput]);
    return <div data-testid="mock-replay-stage" />;
  };
  return { default: MockStage };
});

const SESSION_ONLY_MATCH: HistoricalMatchRecord = {
  match_guid: 'session-only-fives-42',
  record_start_timestamp: 1700000000,
  map_name: 'DFH Stadium',
  playlist: 11,
  replay_url: '',
  download_status: 'DOWNLOADED',
  local_file_path: 'replays/session.replay',
  upload_status: 'PENDING',
  ballchasing_id: '',
  ballchasing_url: '',
  retry_count: 0,
  last_error: '',
  blue_score: 3,
  orange_score: 1,
  winner_team: 0,
  replay_stats_json: '',
  created_at: '2026-10-16T12:00:00Z',
  updated_at: '2026-10-16T12:05:00Z',
  stats: {
    match_guid: 'session-only-fives-42',
    map_name: 'DFH Stadium',
    playlist: 11,
    blue_score: 3,
    orange_score: 1,
    winner_team: 0,
    duration: 300,
    overtime: false,
    date: '2026-10-16T12:00:00Z',
    players: [
      {
        name: 'DriverA',
        platform: 'Steam',
        online_id: 'steam_a',
        team: 0,
        score: 500,
        goals: 3,
        assists: 0,
        saves: 2,
        shots: 5,
        demos: 1,
        boost: { bpm: 410 },
      },
    ],
  },
};

describe('HistoricalMatchDetailModal session-only fives sync projection', () => {
  beforeEach(() => {
    lastStageProps = null;
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it('projects per-player LF/HF counts onto Core table cells when res.match is omitted', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString();
      if (url.endsWith('/fives') && init?.method === 'POST') {
        return new Response(
          JSON.stringify({
            status: 'ok',
            match_guid: 'session-only-fives-42',
            low_fives: 2,
            high_fives: 1,
            fives_parsed: true,
            players_updated: 1,
            players: [
              {
                player_id: 'Steam|steam_a|0',
                player_name: 'DriverA',
                team: 0,
                low_fives: 2,
                high_fives: 1,
              },
            ],
            fives_events: [
              { type: 'low_five', timestamp_seconds: 50, frame: 1000, player_name: 'DriverA', player_id: 'Steam|steam_a|0', team: 0 },
              { type: 'low_five', timestamp_seconds: 120, frame: 2400, player_name: 'DriverA', player_id: 'Steam|steam_a|0', team: 0 },
              { type: 'high_five', timestamp_seconds: 210, frame: 4200, player_name: 'DriverA', player_id: 'Steam|steam_a|0', team: 0 },
            ],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }
      if (url.endsWith('/replay/status')) {
        return new Response(
          JSON.stringify({
            match_guid: 'session-only-fives-42',
            available: true,
            source: 'local',
            local_available: true,
            ballchasing_available: false,
            ballchasing_configured: false,
            ballchasing_id: '',
            ballchasing_url: '',
            filename: 'session.replay',
            size_bytes: 4,
            download_url: '/api/matches/session-only-fives-42/replay',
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
        headers: { 'Content-Length': '4', 'X-Replay-Source': 'local', 'X-Replay-Filename': 'session.replay' },
      });
    });

    const onMatchUpdated = vi.fn();
    const { container } = await mount(
      <HistoricalMatchDetailModal
        match={SESSION_ONLY_MATCH}
        initialTab="replay"
        onClose={vi.fn()}
        onMatchUpdated={onMatchUpdated}
      />,
    );
    await flush(30);

    await act(async () => {
      lastStageProps?.onFivesExtracted?.({
        matchGuid: 'session-only-fives-42',
        fromServerBacked: true,
        hasFives: true,
        payload: {
          players: [{ player_id: 'Steam|steam_a|0', player_name: 'DriverA', team: 0, low_fives: 2, high_fives: 1 }],
          events: [],
        },
      });
    });
    await flush(20);

    expect(onMatchUpdated).toHaveBeenCalledTimes(1);
    const updatedMatch = onMatchUpdated.mock.calls[0][0] as HistoricalMatchRecord;
    expect(updatedMatch.stats?.players[0].low_fives).toBe(2);
    expect(updatedMatch.stats?.players[0].high_fives).toBe(1);
    expect(updatedMatch.stats?.players[0].core?.low_fives).toBe(2);
    expect(updatedMatch.stats?.players[0].core?.high_fives).toBe(1);

    await clickText(container, '1. CORE & MECHANICS');
    const blueSection = container.querySelector('[data-testid="box-score-blue"]')!;
    expect(blueSection.querySelector('[title="Low Fives"]')?.textContent).toBe('2');
    expect(blueSection.querySelector('[title="High Fives"]')?.textContent).toBe('1');
  });
});
