// @vitest-environment happy-dom
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { DashboardProvider } from '../../context/DashboardContext';
import type { CurrentMatchResponse, SessionMatchDetail } from '../../types/api';
import { emptyRoleStats } from '../../utils/roleStats';
import { cleanup, flush, mount } from '../../test/dom';
import { sessionMatchToHistoricalRecord } from '../historical/historyData';
import { PlayerDossierView } from './PlayerDossierView';
import { PlayerProfileDialog } from './PlayerProfileDialog';

const BASE_PROFILE = {
  player_id: 'Steam|TestPilot|0',
  platform: 'Steam',
  player_name: 'TestPilot',
  ranks_json: JSON.stringify({
    '11': {
      playlist_id: 11,
      playlist_name: 'Ranked Doubles',
      tier: 18,
      division: 2,
      rank_name: 'Champion III',
      mmr: 1475,
      matches_played: 120,
    },
  }),
  notes: '',
  tags: [],
  first_seen_at: '2026-09-01T10:00:00Z',
  last_seen_at: '2026-10-15T18:00:00Z',
  matchups: [
    {
      player_id: 'Steam|TestPilot|0',
      playlist_id: 11,
      wins_as_teammate: 4,
      losses_as_teammate: 1,
      wins_as_opponent: 2,
      losses_as_opponent: 2,
      total_matches: 9,
      last_played_at: '2026-10-15T18:00:00Z',
    },
  ],
};

describe('PlayerDossierView', () => {
  afterEach(() => {
    localStorage.clear();
    cleanup();
    vi.restoreAllMocks();
  });

  it('renders honest empty telemetry state without fake 420/486/518 metrics when unsynced', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input.toString();
        if (url.includes('/matches')) {
          return {
            ok: true,
            status: 200,
            json: async () => ({ matches: [], total: 0, limit: 20, offset: 0 }),
          } as Response;
        }
        return {
          ok: true,
          status: 200,
          json: async () => ({
            ...BASE_PROFILE,
            with_you_stats: emptyRoleStats(5, 4, 1),
            against_you_stats: emptyRoleStats(4, 2, 2),
          }),
        } as Response;
      }),
    );

    const { container } = await mount(
      <DashboardProvider>
        <PlayerDossierView playerId="Steam|TestPilot|0" playerName="TestPilot" />
      </DashboardProvider>,
    );
    await flush(10);

    const withCard = container.querySelector('[data-testid="h2h-with"]')!;
    const vsCard = container.querySelector('[data-testid="h2h-vs"]')!;
    expect(withCard.textContent).toContain('No synced role telemetry');
    expect(vsCard.textContent).toContain('No synced role telemetry');
    expect(withCard.textContent).toContain('—');
    expect(container.textContent).not.toContain('420');
    expect(container.textContent).not.toContain('486');
    expect(container.textContent).not.toContain('518');
  });

  it('renders real synced role telemetry and forwards playlist + date-range query params', async () => {
    const urls: string[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input.toString();
        urls.push(url);
        if (url.includes('/matches')) {
          return {
            ok: true,
            status: 200,
            json: async () => ({
              matches: [
                {
                  match_guid: 'm-100',
                  map_name: 'DFH Stadium',
                  playlist: 11,
                  blue_score: 3,
                  orange_score: 1,
                  created_at: '2026-10-15T18:00:00Z',
                  updated_at: '2026-10-15T18:00:00Z',
                  role: 'opponent',
                  result: 'defeat',
                  local_result: 'victory',
                  stats: {
                    match_guid: 'm-100',
                    map_name: 'DFH Stadium',
                    playlist: 11,
                    blue_score: 3,
                    orange_score: 1,
                    duration: 300,
                    overtime: false,
                    date: '2026-10-15T18:00:00Z',
                    players: [
                      { name: 'TestPilot', platform: 'Steam', online_id: 'TestPilot', team: 1, score: 455, goals: 1, assists: 0, saves: 2, shots: 3, demos: 1, mmr: 1440 },
                      { name: 'You', platform: 'Steam', online_id: 'You', team: 0, score: 510, goals: 3, assists: 1, saves: 1, shots: 5, demos: 0, mmr: 1465 },
                    ],
                  },
                },
              ],
              total: 1,
              limit: 20,
              offset: 0,
            }),
          } as Response;
        }
        return {
          ok: true,
          status: 200,
          json: async () => ({
            ...BASE_PROFILE,
            with_you_stats: emptyRoleStats(5, 4, 1, {
              avg_score: 612,
              avg_goals: 2.4,
              avg_assists: 1.6,
              avg_saves: 2.0,
              avg_shots: 4.5,
              shooting_pct: 53,
              avg_demos_inflicted: 1.2,
              avg_bpm: 445,
              avg_boost: 51,
              avg_supersonic_pct: 22,
            }),
            against_you_stats: emptyRoleStats(4, 2, 2, {
              avg_score: 389,
              avg_goals: 1.1,
              avg_assists: 0.5,
              avg_saves: 1.5,
              avg_shots: 3.0,
              shooting_pct: 37,
              avg_demos_inflicted: 0.8,
              avg_bpm: 390,
              avg_boost: 44,
              avg_supersonic_pct: 16,
            }),
          }),
        } as Response;
      }),
    );

    const { container } = await mount(
      <DashboardProvider>
        <PlayerDossierView playerId="Steam|TestPilot|0" playerName="TestPilot" />
      </DashboardProvider>,
    );
    await flush(10);

    const withCard = container.querySelector('[data-testid="h2h-with"]')!;
    const vsCard = container.querySelector('[data-testid="h2h-vs"]')!;
    expect(withCard.textContent).toContain('612');
    expect(withCard.textContent).toContain('53%');
    expect(vsCard.textContent).toContain('389');
    expect(container.querySelector('[data-testid="profile-match-row"]')?.textContent).toContain('WIN');

    // No ALL or blended EXTRA buttons exist; initial mount is already scoped to 2v2 (playlist=11)
    const dossierBar = container.querySelector('[data-testid="dossier-filter-bar"]')!;
    expect(dossierBar).not.toBeNull();
    const scopeBtns = Array.from(dossierBar.querySelectorAll<HTMLButtonElement>('.prof-pl-btn')).map((b) =>
      b.textContent?.trim(),
    );
    expect(scopeBtns).not.toContain('ALL');
    expect(scopeBtns).not.toContain('EXTRA');
    expect(container.querySelector('[data-testid="blended-modes-note"]')).toBeNull();
    expect(urls.some((u) => u.includes('/api/players/Steam%7CTestPilot%7C0?playlist=11'))).toBe(true);

    // Scope playlist to individual Extra mode (27 Hoops) and date range to 7D locally inside the dossier filter bar
    const extraBtn = dossierBar.querySelector<HTMLButtonElement>('[data-mode-btn="extra"]')!;
    expect(extraBtn).not.toBeNull();
    await act(async () => extraBtn.click());
    const hoopsItem = Array.from(dossierBar.querySelectorAll<HTMLButtonElement>('[role="menuitemradio"]')).find(
      (b) => b.textContent?.includes('HOOPS'),
    )!;
    await act(async () => hoopsItem.click());

    const dateSelect = dossierBar.querySelector<HTMLSelectElement>('[data-testid="dossier-date-range"]')!;
    await act(async () => {
      dateSelect.value = '7d';
      dateSelect.dispatchEvent(new Event('change', { bubbles: true }));
    });
    await flush(10);

    expect(urls.some((u) => u.includes('/api/players/Steam%7CTestPilot%7C0?') && u.includes('playlist=27') && u.includes('from='))).toBe(true);
    expect(urls.some((u) => u.includes('/api/players/Steam%7CTestPilot%7C0/matches?') && u.includes('playlist=27') && u.includes('from='))).toBe(true);

    // Clicking WITH YOU and then CLEAR FILTERS clears role filter while preserving playlist=27
    await act(async () => (withCard as HTMLElement).click());
    expect(container.querySelector('[data-testid="active-filter-summary"]')?.textContent).toContain('WITH YOU (TEAMMATE)');
    const clearBtn = Array.from(container.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('CLEAR FILTERS'),
    )!;
    await act(async () => clearBtn.click());
    await flush(10);
    expect(container.querySelector('[data-testid="active-filter-summary"]')).toBeNull();
    expect(extraBtn.textContent).toContain('HOOPS');
  });

  it('computes live threat badges from liveMatch prop in non-demo mode and hides mock badges when null', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input.toString();
        if (url.includes('/matches')) {
          return {
            ok: true,
            status: 200,
            json: async () => ({ matches: [], total: 0, limit: 10, offset: 0 }),
          } as Response;
        }
        return {
          ok: true,
          status: 200,
          json: async () => ({
            ...BASE_PROFILE,
            with_you_stats: emptyRoleStats(5, 4, 1),
            against_you_stats: emptyRoleStats(4, 2, 2),
          }),
        } as Response;
      }),
    );

    const liveMatch: CurrentMatchResponse = {
      active_match: true,
      match_ended: false,
      match_guid: 'live-match-1',
      playlist_id: 11,
      playlist_name: 'Ranked Doubles',
      teammates: [],
      local_player: {
        player_id: 'Epic|Me|0',
        platform: 'Epic',
        name: 'Me',
        team_num: 0,
        is_local: true,
        is_bot: false,
        stats: { score: 100, goals: 1, assists: 0, saves: 0, shots: 2, demos: 0 },
        current_rank: {
          playlist_id: 11,
          playlist_name: 'Ranked Doubles',
          tier: 15,
          division: 0,
          rank_name: 'Diamond III',
          mmr: 1000,
          matches_played: 10,
        },
      },
      opponents: [
        {
          player_id: 'Steam|TestPilot|0',
          platform: 'Steam',
          name: 'TestPilot',
          team_num: 1,
          is_local: false,
          is_bot: false,
          stats: { score: 200, goals: 2, assists: 0, saves: 1, shots: 4, demos: 0 },
          current_rank: {
            playlist_id: 11,
            playlist_name: 'Ranked Doubles',
            tier: 18,
            division: 2,
            rank_name: 'Champion III',
            mmr: 1475,
            matches_played: 120,
          },
        },
      ],
      updated_at: '2026-10-15T18:00:00Z',
    };

    await mount(
      <DashboardProvider>
        <PlayerProfileDialog
          playerId="Steam|TestPilot|0"
          playerName="TestPilot"
          onClose={() => {}}
          liveMatch={liveMatch}
        />
      </DashboardProvider>,
    );
    await flush(10);

    expect(document.body.textContent).toContain('HIGHER MMR (+475 VS YOU)');

    cleanup();
    await mount(
      <DashboardProvider>
        <PlayerProfileDialog
          playerId="Steam|TestPilot|0"
          playerName="TestPilot"
          onClose={() => {}}
          liveMatch={null}
        />
      </DashboardProvider>,
    );
    await flush(10);

    expect(document.body.textContent).not.toContain('HIGHER MMR');
  });

  it('uses neutral PENDING defaults and empty map_name when converting unsampled session match', () => {
    const match: SessionMatchDetail = {
      match_guid: 'unsampled-guid-001',
      playlist_id: 11,
      playlist_name: 'Ranked Doubles',
      started_at: '2026-10-15T17:50:00Z',
      ended_at: '2026-10-15T18:00:00Z',
      duration_seconds: 310,
      result: 'victory',
      blue_score: 3,
      orange_score: 1,
      starting_mmr: 1400,
      ending_mmr: 1409,
      mmr_change: 9,
      players: [],
    };
    const rec = sessionMatchToHistoricalRecord(match);
    expect(rec.map_name).toBe('');
    expect(rec.download_status).toBe('PENDING');
    expect(rec.upload_status).toBe('PENDING');
    expect(rec.stats?.map_name).toBe('');
  });

  it('renders only the inspected player low/high fives on PlayerMatchHistoryList rows instead of match totals', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input.toString();
        if (url.includes('/matches')) {
          return {
            ok: true,
            status: 200,
            json: async () => ({
              matches: [
                {
                  match_guid: 'm-fives-player-has-one',
                  map_name: 'DFH Stadium',
                  playlist: 11,
                  blue_score: 4,
                  orange_score: 2,
                  low_fives: 3,
                  high_fives: 1,
                  created_at: '2026-10-15T18:00:00Z',
                  updated_at: '2026-10-15T18:00:00Z',
                  role: 'teammate',
                  result: 'victory',
                  local_result: 'victory',
                  player_stats: {
                    match_guid: 'm-fives-player-has-one',
                    player_id: 'Steam|TestPilot|0',
                    team_num: 0,
                    is_local: false,
                    won: true,
                    score: 500,
                    goals: 2,
                    assists: 1,
                    saves: 1,
                    shots: 4,
                    demos: 0,
                    low_fives: 1,
                    high_fives: 0,
                  },
                },
                {
                  match_guid: 'm-fives-other-player-only',
                  map_name: 'Mannfield',
                  playlist: 11,
                  blue_score: 3,
                  orange_score: 1,
                  low_fives: 2,
                  high_fives: 1,
                  created_at: '2026-10-15T17:00:00Z',
                  updated_at: '2026-10-15T17:00:00Z',
                  role: 'teammate',
                  result: 'victory',
                  local_result: 'victory',
                  player_stats: {
                    match_guid: 'm-fives-other-player-only',
                    player_id: 'Steam|TestPilot|0',
                    team_num: 0,
                    is_local: false,
                    won: true,
                    score: 390,
                    goals: 1,
                    assists: 1,
                    saves: 2,
                    shots: 3,
                    demos: 1,
                    low_fives: 0,
                    high_fives: 0,
                  },
                },
              ],
              total: 2,
              limit: 20,
              offset: 0,
            }),
          } as Response;
        }
        return {
          ok: true,
          status: 200,
          json: async () => ({
            ...BASE_PROFILE,
            total_low_fives: 1,
            total_high_fives: 0,
            with_you_stats: emptyRoleStats(2, 2, 0, { total_low_fives: 1, total_high_fives: 0 }),
            against_you_stats: emptyRoleStats(0, 0, 0),
          }),
        } as Response;
      }),
    );

    const { container } = await mount(
      <DashboardProvider>
        <PlayerDossierView playerId="Steam|TestPilot|0" playerName="TestPilot" />
      </DashboardProvider>,
    );
    await flush(10);

    const matchRows = Array.from(container.querySelectorAll<HTMLElement>('[data-testid="profile-match-row"]'));
    expect(matchRows).toHaveLength(2);
    // Row 1: inspected player has LF 1, HF 0 (NOT match total LF 3 / HF 1)
    expect(matchRows[0].textContent).toContain('LF 1');
    expect(matchRows[0].textContent).not.toContain('LF 3');
    expect(matchRows[0].textContent).not.toContain('HF 1');
    // Row 2: inspected player has 0 fives despite match total LF 2 / HF 1 -> no fives badge
    expect(matchRows[1].querySelector('[data-testid="fives-count-badges"]')).toBeNull();
  });
});
