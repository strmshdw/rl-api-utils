import { describe, it, expect } from 'vitest';
import {
  buildLiveSessionPartyStats,
  resolvePreviousSessionMatch,
} from './liveSessionParty';
import type {
  CurrentMatchResponse,
  LobbyPlayer,
  PartyTeammateSessionStats,
  SessionMatchDetail,
  SessionMatchPlayer,
  SessionResponse,
} from '../types/api';
import { SAMPLE_CURRENT_MATCH, SAMPLE_SESSION_RESPONSE } from './sampleData';

function makeSessionPlayer(
  over: Partial<SessionMatchPlayer> & { player_id: string; name: string; team_num: number },
): SessionMatchPlayer {
  return {
    platform: 'Steam',
    is_local: false,
    is_bot: false,
    won: true,
    stats: { score: 400, goals: 1, assists: 1, saves: 2, shots: 3, demos: 1 },
    rank_name: 'Grand Champion I',
    tier: 16,
    division: 2,
    mmr: 1490,
    ...over,
  };
}

function makeLobbyPlayer(
  over: Partial<LobbyPlayer> & { player_id: string; name: string; team_num: number },
): LobbyPlayer {
  return {
    platform: 'Steam',
    is_local: false,
    is_bot: false,
    stats: { score: 100, goals: 0, assists: 0, saves: 0, shots: 0, demos: 0 },
    current_rank: {
      playlist_id: 11,
      playlist_name: 'Ranked Doubles',
      tier: 16,
      division: 2,
      rank_name: 'Grand Champion I',
      mmr: 1500,
    },
    ...over,
  };
}

function makeMatch(over: Partial<SessionMatchDetail> & { match_guid: string }): SessionMatchDetail {
  return {
    playlist_id: 11,
    playlist_name: 'Ranked Doubles',
    started_at: '2026-12-14T20:00:00Z',
    ended_at: '2026-12-14T20:06:00Z',
    duration_seconds: 320,
    result: 'victory',
    local_team: 0,
    winner_team: 0,
    blue_score: 3,
    orange_score: 1,
    starting_mmr: 1480,
    ending_mmr: 1489,
    mmr_change: 9,
    players: [
      makeSessionPlayer({ player_id: 'Epic|me|0', platform: 'Epic', name: 'Me', team_num: 0, is_local: true }),
      makeSessionPlayer({ player_id: 'Steam|friend1|0', name: 'DuoPal', team_num: 0 }),
      makeSessionPlayer({ player_id: 'Steam|opp1|0', name: 'OppOne', team_num: 1, won: false }),
      makeSessionPlayer({ player_id: 'Steam|opp2|0', name: 'OppTwo', team_num: 1, won: false }),
    ],
    ...over,
  };
}

function makeSession(over: Partial<SessionResponse> = {}): SessionResponse {
  return {
    session_id: 'sess-1',
    started_at: '2026-12-14T19:50:00Z',
    uptime: '30m',
    total_matches: 0,
    total_wins: 0,
    total_losses: 0,
    win_rate: 0,
    playlists: {},
    matches: [],
    ...over,
  };
}

describe('resolvePreviousSessionMatch', () => {
  it('returns null when session has no matches', () => {
    expect(resolvePreviousSessionMatch(null, SAMPLE_CURRENT_MATCH)).toBeNull();
    expect(resolvePreviousSessionMatch(makeSession(), SAMPLE_CURRENT_MATCH)).toBeNull();
  });

  it('picks the latest chronological match across playlists', () => {
    const older2v2 = makeMatch({
      match_guid: 'g-old',
      playlist_id: 11,
      ended_at: '2026-12-14T20:05:00Z',
    });
    const newer3v3 = makeMatch({
      match_guid: 'g-new',
      playlist_id: 13,
      playlist_name: 'Ranked Standard',
      ended_at: '2026-12-14T20:15:00Z',
    });
    const session = makeSession({ matches: [newer3v3, older2v2] });
    const liveMatch: CurrentMatchResponse = {
      ...SAMPLE_CURRENT_MATCH,
      match_guid: 'g-live',
      playlist_id: 11,
    };

    expect(resolvePreviousSessionMatch(session, liveMatch)?.match_guid).toBe('g-new');
  });

  it('excludes the currently active/concluded match_guid (case-insensitive) to avoid duplicating the final box score', () => {
    const game1 = makeMatch({ match_guid: 'Game-1', ended_at: '2026-12-14T20:06:00Z' });
    const game2 = makeMatch({ match_guid: 'Game-2', ended_at: '2026-12-14T20:14:00Z' });
    const session = makeSession({ matches: [game1, game2] });
    const concludedGame2: CurrentMatchResponse = {
      ...SAMPLE_CURRENT_MATCH,
      active_match: false,
      match_ended: true,
      match_guid: 'game-2',
    };

    expect(resolvePreviousSessionMatch(session, concludedGame2)?.match_guid).toBe('Game-1');

    // If Game 1 just concluded and is the only match in the session, return null
    const singleSession = makeSession({ matches: [game1] });
    const concludedGame1: CurrentMatchResponse = {
      ...SAMPLE_CURRENT_MATCH,
      active_match: false,
      match_ended: true,
      match_guid: 'GAME-1',
    };
    expect(resolvePreviousSessionMatch(singleSession, concludedGame1)).toBeNull();
  });
});

describe('buildLiveSessionPartyStats', () => {
  it('prefers backend-authoritative session.party_teammates and resolves active-playlist rank', () => {
    const backendMate: PartyTeammateSessionStats = {
      player_id: 'Steam|friend1|0',
      platform: 'Steam',
      name: 'DuoPal',
      is_in_current_match: true,
      games_together: 2,
      wins_together: 2,
      losses_together: 0,
      win_rate: 100,
      score: 980,
      goals: 4,
      assists: 2,
      saves: 3,
      shots: 8,
      demos: 2,
      low_fives: 2,
      high_fives: 1,
      avg_score: 490,
      avg_goals: 2.0,
      avg_assists: 1.0,
      avg_saves: 1.5,
      avg_shots: 4.0,
      avg_demos: 1.0,
      shooting_pct: 50,
      current_rank: {
        playlist_id: 13,
        playlist_name: 'Ranked Standard',
        tier: 15,
        division: 1,
        rank_name: 'Champion III',
        mmr: 1410,
        matches_played: 30,
      },
      ranks: {
        '11': {
          playlist_id: 11,
          playlist_name: 'Ranked Doubles',
          tier: 17,
          division: 1,
          rank_name: 'Grand Champion II',
          mmr: 1580,
          matches_played: 90,
        },
      },
    };

    const session = makeSession({
      total_matches: 2,
      total_wins: 2,
      total_losses: 0,
      matches: [
        makeMatch({ match_guid: 'g1', ended_at: '2026-12-14T20:06:00Z' }),
        makeMatch({ match_guid: 'g2', ended_at: '2026-12-14T20:14:00Z' }),
      ],
      party_teammates: [backendMate],
    });
    const liveMatch: CurrentMatchResponse = {
      ...SAMPLE_CURRENT_MATCH,
      match_guid: 'g3',
      playlist_id: 11,
      local_team: 0,
      local_player: makeLobbyPlayer({ player_id: 'Epic|me|0', platform: 'Epic', name: 'Me', team_num: 0, is_local: true }),
      teammates: [],
      opponents: [],
    };

    const res = buildLiveSessionPartyStats(session, liveMatch);
    expect(res.hasParty).toBe(true);
    expect(res.partyTeammates).toHaveLength(1);
    expect(res.partyTeammates[0].name).toBe('DuoPal');
    expect(res.partyTeammates[0].lowFives).toBe(2);
    expect(res.partyTeammates[0].highFives).toBe(1);
    expect(res.partyTeammates[0].rank?.mmr).toBe(1580);
    expect(res.partyTeammates[0].rank?.rank_name).toBe('Grand Champion II');
  });

  it('fallback immediately detects Game 1 + live Game 2 teammate and excludes opponent-turned-teammate, bots, and one-off teammates', () => {
    const game1 = makeMatch({
      match_guid: 'g1',
      players: [
        makeSessionPlayer({
          player_id: 'Epic|me|0',
          platform: 'Epic',
          name: 'Me',
          team_num: 0,
          is_local: true,
          low_fives: 1,
          high_fives: 0,
        }),
        makeSessionPlayer({
          player_id: 'Steam|friend1|0',
          name: 'DuoPal',
          team_num: 0,
          stats: { score: 520, goals: 2, assists: 1, saves: 2, shots: 5, demos: 1 },
          low_fives: 1,
          high_fives: 1,
        }),
        makeSessionPlayer({
          player_id: 'Unknown|0|0',
          platform: 'Unknown',
          name: 'Maverick',
          team_num: 0,
          is_bot: true,
        }),
        makeSessionPlayer({
          player_id: 'Steam|randopp|0',
          name: 'WasOpponent',
          team_num: 1,
          won: false,
        }),
      ],
    });
    const session = makeSession({
      total_matches: 1,
      total_wins: 1,
      total_losses: 0,
      matches: [game1],
    });

    const liveGame2: CurrentMatchResponse = {
      ...SAMPLE_CURRENT_MATCH,
      active_match: true,
      match_ended: false,
      match_guid: 'g2',
      playlist_id: 13,
      local_team: 0,
      local_player: makeLobbyPlayer({ player_id: 'Epic|me|0', platform: 'Epic', name: 'Me', team_num: 0, is_local: true }),
      teammates: [
        makeLobbyPlayer({ player_id: 'Steam|friend1|0', name: 'DuoPal', team_num: 0 }),
        makeLobbyPlayer({ player_id: 'Steam|randopp|0', name: 'WasOpponent', team_num: 0 }),
        makeLobbyPlayer({ player_id: 'Unknown|0|0', platform: 'Unknown', name: 'Maverick', team_num: 0, is_bot: true }),
      ],
      opponents: [],
    };

    const res = buildLiveSessionPartyStats(session, liveGame2);
    expect(res.hasParty).toBe(true);
    expect(res.partyTeammates.map((m) => m.name)).toEqual(['DuoPal']);
    expect(res.partyTeammates[0].isInCurrentMatch).toBe(true);
    expect(res.partyTeammates[0].games).toBe(1);
    expect(res.partyTeammates[0].score).toBe(520);
    expect(res.partyTeammates[0].lowFives).toBe(1);
    expect(res.partyTeammates[0].highFives).toBe(1);
    expect(res.localRow?.lowFives).toBe(1);
  });

  it('retains earlier-in-session party teammate (2+ completed games) with isInCurrentMatch=false when solo in Game 3', () => {
    const g1 = makeMatch({ match_guid: 'g1', ended_at: '2026-12-14T20:06:00Z' });
    const g2 = makeMatch({ match_guid: 'g2', ended_at: '2026-12-14T20:14:00Z', result: 'defeat', winner_team: 1, blue_score: 1, orange_score: 2 });
    const session = makeSession({ total_matches: 2, total_wins: 1, total_losses: 1, matches: [g1, g2] });
    const soloGame3: CurrentMatchResponse = {
      ...SAMPLE_CURRENT_MATCH,
      active_match: true,
      match_ended: false,
      match_guid: 'g3',
      local_team: 0,
      local_player: makeLobbyPlayer({ player_id: 'Epic|me|0', platform: 'Epic', name: 'Me', team_num: 0, is_local: true }),
      teammates: [makeLobbyPlayer({ player_id: 'Steam|random3|0', name: 'RandomSolo', team_num: 0 })],
      opponents: [],
    };

    const res = buildLiveSessionPartyStats(session, soloGame3);
    expect(res.hasParty).toBe(true);
    expect(res.partyTeammates).toHaveLength(1);
    expect(res.partyTeammates[0].name).toBe('DuoPal');
    expect(res.partyTeammates[0].isInCurrentMatch).toBe(false);
    expect(res.partyTeammates[0].games).toBe(2);
    expect(res.partyTeammates[0].wins).toBe(1);
    expect(res.partyTeammates[0].losses).toBe(1);
  });

  it('does not double-count a just-concluded match_guid already present in session.matches', () => {
    const g1 = makeMatch({ match_guid: 'g1' });
    const session = makeSession({ total_matches: 1, total_wins: 1, total_losses: 0, matches: [g1] });
    const concludedG1: CurrentMatchResponse = {
      ...SAMPLE_CURRENT_MATCH,
      active_match: false,
      match_ended: true,
      match_guid: 'g1',
      local_team: 0,
      local_player: makeLobbyPlayer({ player_id: 'Epic|me|0', platform: 'Epic', name: 'Me', team_num: 0, is_local: true }),
      teammates: [makeLobbyPlayer({ player_id: 'Steam|friend1|0', name: 'DuoPal', team_num: 0 })],
      opponents: [],
    };

    const res = buildLiveSessionPartyStats(session, concludedG1);
    expect(res.hasParty).toBe(false);
    expect(res.partyTeammates).toHaveLength(0);
  });

  it('detects AeroPulse and excludes SkylineRL and opponents in demo SAMPLE_SESSION_RESPONSE', () => {
    const res = buildLiveSessionPartyStats(SAMPLE_SESSION_RESPONSE, SAMPLE_CURRENT_MATCH);
    expect(res.hasParty).toBe(true);
    expect(res.partyTeammates.map((p) => p.name)).toEqual(['AeroPulse']);
    expect(res.partyTeammates[0].isInCurrentMatch).toBe(true);
    expect(res.partyTeammates[0].games).toBe(5);
    expect(res.partyTeammates[0].wins).toBe(4);
    expect(res.partyTeammates[0].losses).toBe(1);
    expect(res.localRow?.games).toBe(5);
    expect(res.localRow?.score).toBe(2410);
  });

  it('reconciles local MMR from session playlist snapshot and marks concluded-match teammates with wasInConcludedMatch during match_ended', () => {
    const g1 = makeMatch({ match_guid: 'g1', ended_at: '2026-12-14T20:06:00Z' });
    const g2 = makeMatch({ match_guid: 'g2', ended_at: '2026-12-14T20:14:00Z', ending_mmr: 1499, mmr_change: 9 });
    const backendTeammates: PartyTeammateSessionStats[] = [
      {
        player_id: 'Steam|friend1|0',
        platform: 'Steam',
        name: 'DuoPal',
        is_in_current_match: false,
        games_together: 2,
        wins_together: 2,
        losses_together: 0,
        win_rate: 100,
        score: 900,
        goals: 3,
        assists: 2,
        saves: 4,
        shots: 7,
        demos: 2,
        low_fives: 2,
        high_fives: 0,
        avg_score: 450,
        avg_goals: 1.5,
        avg_assists: 1,
        avg_saves: 2,
        avg_shots: 3.5,
        avg_demos: 1,
        shooting_pct: 42.9,
      },
      {
        player_id: 'Epic|earlier1|0',
        platform: 'Epic',
        name: 'EarlierPal',
        is_in_current_match: false,
        games_together: 2,
        wins_together: 1,
        losses_together: 1,
        win_rate: 50,
        score: 700,
        goals: 1,
        assists: 1,
        saves: 2,
        shots: 4,
        demos: 0,
        low_fives: 0,
        high_fives: 0,
        avg_score: 350,
        avg_goals: 0.5,
        avg_assists: 0.5,
        avg_saves: 1,
        avg_shots: 2,
        avg_demos: 0,
        shooting_pct: 25,
      },
    ];
    const session = makeSession({
      total_matches: 2,
      total_wins: 2,
      total_losses: 0,
      playlists: {
        '11': {
          playlist_id: 11,
          playlist_name: 'Ranked Doubles',
          matches_played: 2,
          wins: 2,
          losses: 0,
          win_rate: 100,
          initial_mmr: 1480,
          current_mmr: 1499,
          mmr_delta: 19,
        },
      },
      matches: [g1, g2],
      party_teammates: backendTeammates,
    });
    const concludedG2: CurrentMatchResponse = {
      ...SAMPLE_CURRENT_MATCH,
      active_match: false,
      match_ended: true,
      match_guid: 'g2',
      playlist_id: 11,
      local_team: 0,
      local_player: makeLobbyPlayer({
        player_id: 'Epic|me|0',
        platform: 'Epic',
        name: 'Me',
        team_num: 0,
        is_local: true,
        current_rank: {
          playlist_id: 11,
          playlist_name: 'Ranked Doubles',
          tier: 16,
          division: 2,
          rank_name: 'Grand Champion I',
          mmr: 1490, // stale pre-Game-2 MMR
        },
      }),
      teammates: [makeLobbyPlayer({ player_id: 'Steam|friend1|0', name: 'DuoPal', team_num: 0 })],
      opponents: [],
    };

    const res = buildLiveSessionPartyStats(session, concludedG2);
    expect(res.localRow?.rank?.mmr).toBe(1499);
    expect(res.partyTeammates[0].name).toBe('DuoPal');
    expect(res.partyTeammates[0].isInCurrentMatch).toBe(false);
    expect(res.partyTeammates[0].wasInConcludedMatch).toBe(true);
    expect(res.partyTeammates[1].name).toBe('EarlierPal');
    expect(res.partyTeammates[1].wasInConcludedMatch).toBe(false);
  });

  it('falls back to session.local_ranks for local player when live rank is absent or unranked', () => {
    const g1 = makeMatch({
      match_guid: 'g-unranked',
      playlist_id: 11,
      players: [
        makeSessionPlayer({
          player_id: 'Epic|me|0',
          platform: 'Epic',
          name: 'Me',
          team_num: 0,
          is_local: true,
          rank_name: 'Unranked',
          tier: 0,
          division: 0,
          mmr: 0,
        }),
      ],
    });
    const session = makeSession({
      total_matches: 1,
      total_wins: 1,
      matches: [g1],
      local_ranks: {
        '11': {
          playlist_id: 11,
          playlist_name: 'Ranked Doubles',
          tier: 19,
          division: 3,
          rank_name: 'Grand Champion I',
          mmr: 1515,
          matches_played: 64,
        },
      },
    });
    const liveUnranked: CurrentMatchResponse = {
      ...SAMPLE_CURRENT_MATCH,
      match_guid: 'g-live-2',
      playlist_id: 11,
      local_player: makeLobbyPlayer({
        player_id: 'Epic|me|0',
        platform: 'Epic',
        name: 'Me',
        team_num: 0,
        is_local: true,
        current_rank: {
          playlist_id: 11,
          playlist_name: 'Ranked Doubles',
          tier: 0,
          division: 0,
          rank_name: 'Unranked',
          mmr: 0,
        },
        ranks: {},
      }),
      teammates: [],
      opponents: [],
    };

    const res = buildLiveSessionPartyStats(session, liveUnranked);
    expect(res.localRow?.rank?.rank_name).toBe('Grand Champion I');
    expect(res.localRow?.rank?.mmr).toBe(1515);
    expect(res.localRow?.rank?.division).toBe(3);
  });

  it('never stamps a different playlist rank onto the active playlist in local or party fallback', () => {
    const match3v3 = makeMatch({
      match_guid: 'g-3v3-1',
      playlist_id: 13,
      playlist_name: 'Ranked Standard',
      ended_at: '2026-12-14T20:10:00Z',
      players: [
        makeSessionPlayer({
          player_id: 'Epic|me|0',
          platform: 'Epic',
          name: 'Me',
          team_num: 0,
          is_local: true,
          rank_name: 'Grand Champion II',
          tier: 20,
          division: 1,
          mmr: 1620,
        }),
        makeSessionPlayer({
          player_id: 'Steam|friend1|0',
          name: 'DuoPal',
          team_num: 0,
          rank_name: 'Grand Champion II',
          tier: 20,
          division: 2,
          mmr: 1640,
        }),
      ],
    });
    const match3v3Second = makeMatch({
      ...match3v3,
      match_guid: 'g-3v3-2',
      ended_at: '2026-12-14T20:18:00Z',
    });

    // Active match is Ranked Doubles (11), where neither player has a playlist 11 rank
    const live2v2Unranked: CurrentMatchResponse = {
      ...SAMPLE_CURRENT_MATCH,
      match_guid: 'g-2v2-live',
      playlist_id: 11,
      playlist_name: 'Ranked Doubles',
      local_team: 0,
      local_player: makeLobbyPlayer({
        player_id: 'Epic|me|0',
        platform: 'Epic',
        name: 'Me',
        team_num: 0,
        is_local: true,
        current_rank: undefined,
        ranks: {},
      }),
      teammates: [
        makeLobbyPlayer({
          player_id: 'Steam|friend1|0',
          name: 'DuoPal',
          team_num: 0,
          current_rank: undefined,
          ranks: {},
        }),
      ],
      opponents: [],
    };

    const sessionNo2v2 = makeSession({
      total_matches: 2,
      total_wins: 2,
      matches: [match3v3, match3v3Second],
    });
    const resIsolated = buildLiveSessionPartyStats(sessionNo2v2, live2v2Unranked);
    expect(resIsolated.localRow?.rank).toBeUndefined();
    expect(resIsolated.partyTeammates[0].rank).toBeUndefined();

    // When an earlier playlist 11 match DOES exist before a newer playlist 13 match, pick the playlist 11 snapshot
    const match2v2 = makeMatch({
      match_guid: 'g-2v2-0',
      playlist_id: 11,
      playlist_name: 'Ranked Doubles',
      ended_at: '2026-12-14T20:02:00Z',
      players: [
        makeSessionPlayer({
          player_id: 'Epic|me|0',
          platform: 'Epic',
          name: 'Me',
          team_num: 0,
          is_local: true,
          rank_name: 'Champion II',
          tier: 17,
          division: 3,
          mmr: 1310,
        }),
        makeSessionPlayer({
          player_id: 'Steam|friend1|0',
          name: 'DuoPal',
          team_num: 0,
          rank_name: 'Champion III',
          tier: 18,
          division: 1,
          mmr: 1385,
        }),
      ],
    });
    const sessionMixed = makeSession({
      total_matches: 3,
      total_wins: 3,
      matches: [match2v2, match3v3, match3v3Second],
    });
    const resMixed = buildLiveSessionPartyStats(sessionMixed, live2v2Unranked);
    expect(resMixed.localRow?.rank?.mmr).toBe(1310);
    expect(resMixed.localRow?.rank?.rank_name).toBe('Champion II');
    expect(resMixed.partyTeammates[0].rank?.mmr).toBe(1385);
    expect(resMixed.partyTeammates[0].rank?.rank_name).toBe('Champion III');
  });
});
