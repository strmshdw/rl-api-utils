// @vitest-environment happy-dom
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { act } from 'react';
import { LiveGameView } from './LiveGameView';
import App from '../../App';
import { DashboardProvider } from '../../context/DashboardContext';
import type {
  CurrentMatchResponse,
  PartyTeammateSessionStats,
  SessionMatchDetail,
  SessionResponse,
} from '../../types/api';
import { SAMPLE_CURRENT_MATCH, SAMPLE_SESSION_RESPONSE } from '../../utils/sampleData';
import { cleanup, flush, mount, setSearch } from '../../test/dom';

const noop = () => {};

function buildSessionWithFivesAndArena(): SessionResponse {
  const prevWithExtras: SessionMatchDetail = {
    ...SAMPLE_SESSION_RESPONSE.matches[0],
    map_name: 'Stadium_P',
    overtime: true,
    low_fives: 2,
    high_fives: 1,
    players: SAMPLE_SESSION_RESPONSE.matches[0].players.map((p, idx) =>
      idx === 0
        ? { ...p, low_fives: 1, high_fives: 1 }
        : idx === 1
        ? { ...p, low_fives: 1, high_fives: 0 }
        : idx === 3
        ? { ...p, is_disconnected: true }
        : p,
    ),
  };

  const partyTeammates: PartyTeammateSessionStats[] = [
    {
      player_id: 'Steam|76561198000000010|0',
      platform: 'Steam',
      name: 'AeroPulse',
      is_in_current_match: true,
      games_together: 5,
      wins_together: 4,
      losses_together: 1,
      win_rate: 80,
      score: 2335,
      goals: 8,
      assists: 5,
      saves: 10,
      shots: 21,
      demos: 4,
      low_fives: 2,
      high_fives: 1,
      avg_score: 467,
      avg_goals: 1.6,
      avg_assists: 1.0,
      avg_saves: 2.0,
      avg_shots: 4.2,
      avg_demos: 0.8,
      shooting_pct: 38.1,
      current_rank: {
        playlist_id: 11,
        playlist_name: 'Ranked Doubles',
        tier: 16,
        division: 3,
        rank_name: 'Grand Champion I',
        mmr: 1502,
        matches_played: 142,
      },
    },
    {
      player_id: 'Epic|earlier_pal|0',
      platform: 'Epic',
      name: 'ClutchMate',
      is_in_current_match: false,
      games_together: 2,
      wins_together: 1,
      losses_together: 1,
      win_rate: 50,
      score: 820,
      goals: 2,
      assists: 2,
      saves: 4,
      shots: 6,
      demos: 1,
      low_fives: 0,
      high_fives: 0,
      avg_score: 410,
      avg_goals: 1.0,
      avg_assists: 1.0,
      avg_saves: 2.0,
      avg_shots: 3.0,
      avg_demos: 0.5,
      shooting_pct: 33.3,
      current_rank: {
        playlist_id: 11,
        playlist_name: 'Ranked Doubles',
        tier: 15,
        division: 4,
        rank_name: 'Champion III',
        mmr: 1420,
        matches_played: 75,
      },
    },
  ];

  return {
    ...SAMPLE_SESSION_RESPONSE,
    total_low_fives: 2,
    total_high_fives: 1,
    matches: [prevWithExtras, ...SAMPLE_SESSION_RESPONSE.matches.slice(1)],
    party_teammates: partyTeammates,
  };
}

describe('LiveGameView — below-the-fold Current Session, Party Stats & Previous Game Box Score', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    setSearch('');
  });

  it('renders Current Session overview, active-playlist highlight, Party Teammate rows (IN GAME + EARLIER), LF/HF badges, and Previous Game Box Score with actions', async () => {
    const onShowSession = vi.fn();
    const onInspectPlayer = vi.fn();
    const onOpenMatchTelemetry = vi.fn();
    const session = buildSessionWithFivesAndArena();

    const { container } = await mount(
      <DashboardProvider>
        <LiveGameView
          match={SAMPLE_CURRENT_MATCH}
          session={session}
          connection="connected"
          columnsOpen={false}
          onCloseColumns={noop}
          onShowSession={onShowSession}
          onInspectPlayer={onInspectPlayer}
          onOpenMatchTelemetry={onOpenMatchTelemetry}
        />
      </DashboardProvider>,
    );

    // Above-the-fold live match stays intact
    expect(container.querySelector('[data-testid="scorebug"]')).not.toBeNull();
    expect(container.querySelectorAll('[data-testid="live-player-card"]')).toHaveLength(4);

    // Section A: Current Session & Party Panel
    const sessionPanel = container.querySelector<HTMLElement>('[data-testid="live-session-panel"]')!;
    expect(sessionPanel).not.toBeNull();
    expect(sessionPanel.textContent).toContain('4–1');
    expect(sessionPanel.textContent).toContain('80% WIN RATE · 5 MATCHES');
    expect(sessionPanel.textContent).toContain('LIVE MODE');
    expect(sessionPanel.textContent).toContain('+29');
    expect(sessionPanel.textContent).toContain('GC1-D2');

    // Active playlist chip is highlighted
    const activeChip = sessionPanel.querySelector('[data-testid="live-session-playlist-11"]');
    expect(activeChip?.getAttribute('data-active-playlist')).toBe('true');
    const otherChip = sessionPanel.querySelector('[data-testid="live-session-playlist-13"]');
    expect(otherChip?.getAttribute('data-active-playlist')).toBe('false');

    // Party header & rows (1 active + 1 departed earlier-session teammate)
    expect(sessionPanel.textContent).toContain('YOU + 1 IN PARTY · 1 EARLIER');
    expect(sessionPanel.querySelector('[data-testid="party-active-badge"]')?.textContent).toBe('IN PARTY (2)');
    const localRow = sessionPanel.querySelector('[data-testid="session-row-local"]')!;
    expect(localRow.textContent).toContain('You');
    expect(localRow.textContent).toContain('5G · 4–1');
    expect(localRow.textContent).toContain('482'); // avg score
    expect(localRow.textContent).toContain('2410'); // total score
    expect(localRow.textContent).toContain('HF 1');
    expect(localRow.textContent).toContain('LF 1');

    const partyRows = Array.from(sessionPanel.querySelectorAll<HTMLElement>('[data-testid="session-row-party"]'));
    expect(partyRows).toHaveLength(2);
    expect(partyRows[0].textContent).toContain('AeroPulse');
    expect(partyRows[0].querySelector('[data-testid="badge-in-party"]')).not.toBeNull();
    expect(partyRows[0].querySelector('[data-testid="badge-in-game"]')).not.toBeNull();
    expect(partyRows[0].textContent).toContain('5G · 4–1');
    expect(partyRows[0].textContent).toContain('467');
    expect(partyRows[0].textContent).toContain('2335');
    expect(partyRows[0].textContent).toContain('HF 1');
    expect(partyRows[0].textContent).toContain('LF 2');

    expect(partyRows[1].textContent).toContain('ClutchMate');
    expect(partyRows[1].querySelector('[data-testid="badge-in-party"]')).toBeNull();
    expect(partyRows[1].querySelector('[data-testid="badge-earlier-session"]')?.textContent).toBe('EARLIER PARTY');
    expect(partyRows[1].querySelector('[data-testid="badge-in-game"]')).toBeNull();
    expect(partyRows[1].querySelector('[data-testid="fives-count-badges"]')).toBeNull(); // 0 fives -> hidden

    // Toggle AVG/G vs TOTAL primary display
    const toggleBtn = sessionPanel.querySelector<HTMLButtonElement>('[data-testid="live-session-stat-mode-toggle"]')!;
    expect(toggleBtn.textContent).toContain('AVG/G');
    await act(async () => {
      toggleBtn.click();
    });
    expect(toggleBtn.textContent).toContain('TOTAL');
    expect(partyRows[0].textContent).toContain('467/G');

    // Click party teammate name -> opens Player Dossier
    const mateNameBtn = partyRows[0].querySelector<HTMLButtonElement>('button')!;
    await act(async () => {
      mateNameBtn.click();
    });
    expect(onInspectPlayer).toHaveBeenCalledWith('Steam|76561198000000010|0', 'AeroPulse');

    // Click VIEW FULL SESSION -> switches to session tab
    await act(async () => {
      sessionPanel.querySelector<HTMLButtonElement>('[data-testid="live-view-full-session-btn"]')!.click();
    });
    expect(onShowSession).toHaveBeenCalledTimes(1);

    // Section B: Previous Game Box Score
    const prevCard = container.querySelector<HTMLElement>('[data-testid="live-previous-match"]')!;
    expect(prevCard).not.toBeNull();
    expect(prevCard.textContent).toContain('PREVIOUS GAME');
    expect(prevCard.querySelector('[data-testid="prev-match-outcome"]')?.textContent).toBe('WIN');
    expect(prevCard.querySelector('[data-testid="prev-match-blue-score"]')?.textContent).toBe('4');
    expect(prevCard.querySelector('[data-testid="prev-match-orange-score"]')?.textContent).toBe('2');
    expect(prevCard.querySelector('[data-testid="prev-match-ot-badge"]')?.textContent).toBe('OT');
    expect(prevCard.querySelector('[data-testid="prev-match-arena"]')?.textContent).toContain('DFH STADIUM');
    expect(prevCard.querySelector('[data-testid="prev-match-mmr-delta"]')?.textContent).toBe('+10');
    expect(prevCard.textContent).toContain('HF 1');
    expect(prevCard.textContent).toContain('LF 2');

    // Blue & Orange team box scores with MVP, DC, LF/HF badges, non-wrapping RANK · DIV header & clickable player
    const prevBlue = prevCard.querySelector('[data-testid="box-score-blue"]')!;
    const prevOrange = prevCard.querySelector('[data-testid="box-score-orange"]')!;
    expect(prevBlue.querySelector('.stat-lbl-rank')?.className).toContain('whitespace-nowrap');
    expect(prevBlue.textContent).toContain('MVP');
    expect(prevBlue.textContent).toContain('LF 1');
    expect(prevOrange.querySelector('[data-testid="box-score-dc"]')?.textContent).toBe('DC');

    // FULL DETAILS & 3D REPLAY actions
    await act(async () => {
      prevCard.querySelector<HTMLButtonElement>('[data-testid="prev-match-details-btn"]')!.click();
    });
    expect(onOpenMatchTelemetry).toHaveBeenCalledWith(session.matches[0], 'core');

    await act(async () => {
      prevCard.querySelector<HTMLButtonElement>('[data-testid="prev-match-watch-replay-btn"]')!.click();
    });
    expect(onOpenMatchTelemetry).toHaveBeenCalledWith(session.matches[0], 'replay');
  });

  it('hides party section in a solo session while showing YOUR SESSION STATS and Previous Game Box Score, and supports fallback detail modal', async () => {
    const soloMatch: SessionMatchDetail = {
      ...SAMPLE_SESSION_RESPONSE.matches[0],
      match_guid: 'solo-prev-1',
      players: SAMPLE_SESSION_RESPONSE.matches[0].players.map((p) =>
        p.player_id === 'Steam|76561198000000010|0' ? { ...p, player_id: 'Steam|oneoff|0', name: 'OneOffMate' } : p,
      ),
    };
    const soloSession: SessionResponse = {
      ...SAMPLE_SESSION_RESPONSE,
      total_matches: 1,
      total_wins: 1,
      total_losses: 0,
      win_rate: 100,
      matches: [soloMatch],
      party_teammates: undefined,
    };
    const activeSolo: CurrentMatchResponse = {
      ...SAMPLE_CURRENT_MATCH,
      match_guid: 'solo-live-2',
      teammates: [
        {
          ...SAMPLE_CURRENT_MATCH.teammates[0],
          player_id: 'Steam|differentmate|0',
          name: 'NewRandom',
        },
      ],
    };

    const { container } = await mount(
      <DashboardProvider>
        <LiveGameView
          match={activeSolo}
          session={soloSession}
          connection="connected"
          columnsOpen={false}
          onCloseColumns={noop}
          onShowSession={noop}
        />
      </DashboardProvider>,
    );

    const sessionPanel = container.querySelector('[data-testid="live-session-panel"]')!;
    expect(sessionPanel.textContent).toContain('YOUR SESSION STATS');
    expect(sessionPanel.querySelector('[data-testid="party-active-badge"]')).toBeNull();
    expect(sessionPanel.querySelectorAll('[data-testid="session-row-party"]')).toHaveLength(0);
    expect(sessionPanel.querySelector('[data-testid="session-row-local"]')).not.toBeNull();

    const prevCard = container.querySelector('[data-testid="live-previous-match"]')!;
    expect(prevCard).not.toBeNull();

    // Without onOpenMatchTelemetry prop, clicking FULL DETAILS opens the fallback modal
    await act(async () => {
      prevCard.querySelector<HTMLButtonElement>('[data-testid="prev-match-details-btn"]')!.click();
    });
    expect(container.querySelector('dialog')).not.toBeNull();
  });

  it('excludes the concluded match_guid from Previous Game Box Score and syncs post-match MMR + LAST MATCH badge during MATCH CONCLUDED', async () => {
    const latestGuid = SAMPLE_SESSION_RESPONSE.matches[0].match_guid; // 'sample-match-001'
    const secondGuid = SAMPLE_SESSION_RESPONSE.matches[1].match_guid; // 'sample-match-002' (3-1 win)

    const updatedSession: SessionResponse = {
      ...SAMPLE_SESSION_RESPONSE,
      playlists: {
        ...SAMPLE_SESSION_RESPONSE.playlists,
        '11': {
          ...SAMPLE_SESSION_RESPONSE.playlists['11'],
          current_mmr: 1499,
          mmr_delta: 43,
        },
      },
    };

    const concludedMatch: CurrentMatchResponse = {
      ...SAMPLE_CURRENT_MATCH,
      active_match: false,
      match_ended: true,
      match_guid: latestGuid,
      result: 'victory',
      winner_team: 0,
    };

    const { container, rerender } = await mount(
      <DashboardProvider>
        <LiveGameView
          match={concludedMatch}
          session={updatedSession}
          connection="connected"
          columnsOpen={false}
          onCloseColumns={noop}
          onShowSession={noop}
        />
      </DashboardProvider>,
    );

    expect(container.querySelector('[data-testid="match-ended-banner"]')).not.toBeNull();
    // Local YOU row reflects updated post-match 1499 MMR (not stale pre-match 1485 MMR)
    const localRow = container.querySelector('[data-testid="session-row-local"]')!;
    expect(localRow.textContent).toContain('1499 MMR');
    // Party teammate from the concluded match shows LAST MATCH (not EARLIER)
    const partyRow = container.querySelector('[data-testid="session-row-party"]')!;
    expect(partyRow.querySelector('[data-testid="badge-in-party"]')).not.toBeNull();
    expect(partyRow.querySelector('[data-testid="badge-last-match"]')?.textContent).toBe('LAST MATCH');
    expect(partyRow.querySelector('[data-testid="badge-earlier-session"]')).toBeNull();

    const prevCard = container.querySelector('[data-testid="live-previous-match"]')!;
    expect(prevCard).not.toBeNull();
    // sample-match-001 (4-2) is excluded; sample-match-002 (3-1, +9) is rendered instead!
    expect(prevCard.querySelector('[data-testid="prev-match-blue-score"]')?.textContent).toBe('3');
    expect(prevCard.querySelector('[data-testid="prev-match-orange-score"]')?.textContent).toBe('1');
    expect(prevCard.querySelector('[data-testid="prev-match-mmr-delta"]')?.textContent).toBe('+9');
    expect(secondGuid).toBe('sample-match-002');

    // When the concluded match was Match #1 (only match in session), Previous Game card is hidden
    const singleMatchSession: SessionResponse = {
      ...SAMPLE_SESSION_RESPONSE,
      total_matches: 1,
      total_wins: 1,
      total_losses: 0,
      matches: [SAMPLE_SESSION_RESPONSE.matches[0]],
    };
    await rerender(
      <DashboardProvider>
        <LiveGameView
          match={concludedMatch}
          session={singleMatchSession}
          connection="connected"
          columnsOpen={false}
          onCloseColumns={noop}
          onShowSession={noop}
        />
      </DashboardProvider>,
    );
    expect(container.querySelector('[data-testid="live-previous-match"]')).toBeNull();
  });

  it('handles Match #1 of a brand-new session gracefully without empty stat tables or Previous Game card', async () => {
    const emptySession: SessionResponse = {
      ...SAMPLE_SESSION_RESPONSE,
      total_matches: 0,
      total_wins: 0,
      total_losses: 0,
      win_rate: 0,
      playlists: {},
      matches: [],
      party_teammates: undefined,
      for_stats: undefined,
      against_stats: undefined,
      most_played_playlist: undefined,
    };

    const { container } = await mount(
      <DashboardProvider>
        <LiveGameView
          match={SAMPLE_CURRENT_MATCH}
          session={emptySession}
          connection="connected"
          columnsOpen={false}
          onCloseColumns={noop}
          onShowSession={noop}
        />
      </DashboardProvider>,
    );

    const sessionPanel = container.querySelector('[data-testid="live-session-panel"]')!;
    expect(sessionPanel).not.toBeNull();
    expect(sessionPanel.textContent).toContain('0–0');
    expect(sessionPanel.textContent).toContain('MATCH #1 IN PROGRESS');
    expect(sessionPanel.textContent).toContain('1485');
    expect(sessionPanel.querySelector('[data-testid="live-session-first-match-note"]')).not.toBeNull();
    expect(sessionPanel.querySelector('[data-testid="session-row-local"]')).toBeNull();
    expect(container.querySelector('[data-testid="live-previous-match"]')).toBeNull();
  });

  it('keeps OBS overlay mode (/?mode=overlay) completely clean without below-the-fold live panels', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input.toString();
        if (url.includes('/api/current-match')) {
          return { ok: true, status: 200, json: async () => SAMPLE_CURRENT_MATCH } as Response;
        }
        if (url.includes('/api/session')) {
          return { ok: true, status: 200, json: async () => SAMPLE_SESSION_RESPONSE } as Response;
        }
        return { ok: true, status: 200, json: async () => ({}) } as Response;
      }),
    );

    setSearch('mode=overlay');
    const { container } = await mount(<App />);
    await flush(15);

    expect(container.querySelector('[data-testid="obs-overlay-view"]')).not.toBeNull();
    expect(container.querySelector('[data-testid="live-session-panel"]')).toBeNull();
    expect(container.querySelector('[data-testid="live-previous-match"]')).toBeNull();
    expect(container.querySelector('[data-testid="live-below-fold"]')).toBeNull();
  });

  it('guards Tile 2 against "—→— MMR" when unranked, uses session.local_ranks fallback, and renders SESSION PARTY for earlier-only teammates', async () => {
    const earlierOnlyMate: PartyTeammateSessionStats = {
      player_id: 'Epic|earlier_only|0',
      platform: 'Epic',
      name: 'EarlierMate',
      is_in_current_match: false,
      games_together: 2,
      wins_together: 1,
      losses_together: 1,
      win_rate: 50,
      score: 700,
      goals: 2,
      assists: 1,
      saves: 3,
      shots: 6,
      demos: 1,
      low_fives: 0,
      high_fives: 0,
      avg_score: 350,
      avg_goals: 1,
      avg_assists: 0.5,
      avg_saves: 1.5,
      avg_shots: 3,
      avg_demos: 0.5,
      shooting_pct: 33.3,
    };

    const unrankedSession: SessionResponse = {
      ...SAMPLE_SESSION_RESPONSE,
      total_matches: 1,
      total_wins: 1,
      total_losses: 0,
      playlists: {
        '11': {
          playlist_id: 11,
          playlist_name: 'Ranked Doubles',
          matches_played: 1,
          wins: 1,
          losses: 0,
          win_rate: 100,
          initial_mmr: 0,
          current_mmr: 0,
          mmr_delta: 0,
        },
      },
      matches: [
        {
          ...SAMPLE_SESSION_RESPONSE.matches[0],
          players: SAMPLE_SESSION_RESPONSE.matches[0].players.map((p) => ({
            ...p,
            rank_name: 'Unranked',
            short_rank: '',
            tier: 0,
            division: 0,
            mmr: 0,
          })),
        },
      ],
      party_teammates: [earlierOnlyMate],
    };

    const unrankedLive: CurrentMatchResponse = {
      ...SAMPLE_CURRENT_MATCH,
      local_player: {
        ...SAMPLE_CURRENT_MATCH.local_player!,
        current_rank: {
          playlist_id: 11,
          playlist_name: 'Ranked Doubles',
          tier: 0,
          division: 0,
          rank_name: 'Unranked',
          mmr: 0,
        },
        ranks: {},
      },
      teammates: [],
    };

    const { container, rerender } = await mount(
      <DashboardProvider>
        <LiveGameView
          match={unrankedLive}
          session={unrankedSession}
          connection="connected"
          columnsOpen={false}
          onCloseColumns={noop}
          onShowSession={noop}
        />
      </DashboardProvider>,
    );

    const tile2 = container.querySelector('[data-kpi="live-session-active-playlist"]')!;
    expect(tile2.textContent).not.toContain('—→—');
    expect(tile2.textContent).toContain('1–0 · UNRANKED');

    // Earlier-only party header shows SESSION PARTY (not IN PARTY (N)) and single EARLIER PARTY badge
    const partyBadge = container.querySelector('[data-testid="party-active-badge"]')!;
    expect(partyBadge.textContent).toBe('SESSION PARTY');
    expect(container.querySelector('[data-testid="live-session-party-section"]')?.textContent).toContain('1 EARLIER');
    const partyRow = container.querySelector('[data-testid="session-row-party"]')!;
    expect(partyRow.querySelector('[data-testid="badge-in-party"]')).toBeNull();
    expect(partyRow.querySelector('[data-testid="badge-earlier-session"]')?.textContent).toBe('EARLIER PARTY');

    // Previous Game box score stacks below 2xl, uses t-on-slab on Orange slab, uses min-w-[560px], and renders "—" for unranked players (not truncated UNRANKED)
    const prevCard = container.querySelector('[data-testid="live-previous-match"]')!;
    const boxGrid = prevCard.querySelector<HTMLElement>('.grid')!;
    expect(boxGrid.classList.contains('2xl:grid-cols-2')).toBe(true);
    expect(boxGrid.classList.contains('xl:grid-cols-2')).toBe(false);
    const orangeSlab = prevCard.querySelector('.t-bg-orange-slab')!;
    expect(orangeSlab.className).toContain('t-on-slab');
    expect(orangeSlab.className).not.toContain('text-white');
    const blueBox = prevCard.querySelector('[data-testid="box-score-blue"]')!;
    expect(blueBox.innerHTML).toContain('min-w-[560px]');
    expect(blueBox.textContent).not.toContain('UNRANKED');
    expect(blueBox.querySelector('[title="Unranked"]')?.textContent).toBe('—');

    // Supplying session.local_ranks SQLite fallback hydrates Tile 2 & local You row cleanly
    const withLocalRanks: SessionResponse = {
      ...unrankedSession,
      local_ranks: {
        '11': {
          playlist_id: 11,
          playlist_name: 'Ranked Doubles',
          tier: 19,
          division: 2,
          rank_name: 'Grand Champion I',
          mmr: 1492,
          matches_played: 80,
        },
      },
    };
    await rerender(
      <DashboardProvider>
        <LiveGameView
          match={unrankedLive}
          session={withLocalRanks}
          connection="connected"
          columnsOpen={false}
          onCloseColumns={noop}
          onShowSession={noop}
        />
      </DashboardProvider>,
    );

    const updatedTile2 = container.querySelector('[data-kpi="live-session-active-playlist"]')!;
    expect(updatedTile2.textContent).toContain('GC1-D2');
    expect(updatedTile2.textContent).toContain('1492 MMR');
    const localRow = container.querySelector('[data-testid="session-row-local"]')!;
    expect(localRow.textContent).toContain('GC1-D2');
    expect(localRow.textContent).toContain('1492 MMR');
  });
});
