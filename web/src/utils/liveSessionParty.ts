import type {
  CurrentMatchResponse,
  LobbyPlayer,
  PartyTeammateSessionStats,
  PlayerPlaylistRank,
  SessionMatchDetail,
  SessionMatchPlayer,
  SessionResponse,
} from '../types/api';
import { chronological } from './sessionSummary';
import { localTeamOf, onlineIdOf } from './broadcastLabels';
import { parsePlatform } from './platforms';

export interface LiveSessionMemberRow {
  playerId: string;
  platform: string;
  name: string;
  isLocal: boolean;
  isInCurrentMatch: boolean;
  wasInConcludedMatch: boolean;
  games: number;
  wins: number;
  losses: number;
  winRate: number;
  score: number;
  goals: number;
  assists: number;
  saves: number;
  shots: number;
  demos: number;
  lowFives: number;
  highFives: number;
  avgScore: number;
  avgGoals: number;
  avgAssists: number;
  avgSaves: number;
  avgShots: number;
  avgDemos: number;
  shootingPct: number;
  rank?: PlayerPlaylistRank;
}

export interface LiveSessionPartySummary {
  localRow: LiveSessionMemberRow | null;
  partyTeammates: LiveSessionMemberRow[];
  hasParty: boolean;
  completedMatches: number;
}

function normalizedGuid(guid?: string | null): string {
  return (guid || '').trim().toLowerCase();
}

function canonicalPlayerKey(playerId?: string | null, name?: string | null): string {
  const online = onlineIdOf(playerId);
  if (online && online !== '0') return `id:${online}`;
  const raw = (playerId || '').trim().toLowerCase();
  if (raw) return `raw:${raw}`;
  const lowerName = (name || '').trim().toLowerCase();
  return lowerName ? `name:${lowerName}` : '';
}

function isBotPlayer(playerId?: string, platform?: string, isBot?: boolean): boolean {
  if (isBot) return true;
  const raw = (playerId || '').trim().toLowerCase();
  if (raw === 'unknown|0|0' || raw.startsWith('bot|')) return true;
  return parsePlatform(platform || playerId, isBot).code === 'bot';
}

function hasUsableRank(rank?: PlayerPlaylistRank): boolean {
  if (!rank) return false;
  if (rank.mmr > 0 || rank.tier > 0) return true;
  const label = (rank.rank_name || rank.short_rank || '').trim().toUpperCase();
  return Boolean(label && label !== 'UNRANKED');
}

function matchPlayerHasRank(player?: SessionMatchPlayer): boolean {
  if (!player) return false;
  if (player.mmr > 0 || player.tier > 0) return true;
  const label = (player.rank_name || player.short_rank || '').trim().toUpperCase();
  return Boolean(label && label !== 'UNRANKED');
}

function resolveRankForPlaylist(
  playlistId: number,
  livePlayer?: LobbyPlayer,
  ranks?: Record<string, PlayerPlaylistRank>,
  currentRank?: PlayerPlaylistRank,
  fallbackMatchPlayer?: SessionMatchPlayer,
): PlayerPlaylistRank | undefined {
  const pidKey = playlistId > 0 ? String(playlistId) : '';

  if (livePlayer) {
    if (pidKey && hasUsableRank(livePlayer.ranks?.[pidKey])) {
      return livePlayer.ranks![pidKey];
    }
    if (
      hasUsableRank(livePlayer.current_rank) &&
      (!playlistId || !livePlayer.current_rank!.playlist_id || livePlayer.current_rank!.playlist_id === playlistId)
    ) {
      return livePlayer.current_rank;
    }
  }

  if (pidKey && hasUsableRank(ranks?.[pidKey])) {
    return ranks![pidKey];
  }
  if (
    hasUsableRank(currentRank) &&
    (!playlistId || !currentRank!.playlist_id || currentRank!.playlist_id === playlistId)
  ) {
    return currentRank;
  }

  if (fallbackMatchPlayer && matchPlayerHasRank(fallbackMatchPlayer)) {
    return {
      playlist_id: playlistId,
      playlist_name: '',
      tier: fallbackMatchPlayer.tier || 0,
      division: fallbackMatchPlayer.division || 0,
      rank_name: fallbackMatchPlayer.rank_name || fallbackMatchPlayer.short_rank || '',
      short_rank: fallbackMatchPlayer.short_rank,
      mmr: fallbackMatchPlayer.mmr || 0,
      matches_played: 0,
    };
  }

  return undefined;
}

/**
 * Resolves the latest completed match in the current session prior to the active or
 * just-concluded match shown at the top of LiveGameView (never duplicating `liveMatch.match_guid`).
 */
export function resolvePreviousSessionMatch(
  session: SessionResponse | null,
  liveMatch: CurrentMatchResponse | null,
): SessionMatchDetail | null {
  const ordered = chronological(session?.matches);
  if (ordered.length === 0) return null;

  const activeGuid = normalizedGuid(liveMatch?.match_guid);
  const eligible = activeGuid
    ? ordered.filter((m) => normalizedGuid(m.match_guid) !== activeGuid)
    : ordered;

  return eligible.length > 0 ? eligible[eligible.length - 1] : null;
}

function dedupeMatchesByGuid(matches: SessionMatchDetail[]): SessionMatchDetail[] {
  const seen = new Map<string, SessionMatchDetail>();
  const anon: SessionMatchDetail[] = [];
  for (const m of matches) {
    const key = normalizedGuid(m.match_guid);
    if (!key) {
      anon.push(m);
      continue;
    }
    seen.set(key, m);
  }
  return chronological([...seen.values(), ...anon]);
}

function collectLocalKeys(
  session: SessionResponse | null,
  liveMatch: CurrentMatchResponse | null,
  matches: SessionMatchDetail[],
): Set<string> {
  const keys = new Set<string>();
  const addId = (id?: string | null) => {
    const k = canonicalPlayerKey(id);
    if (k) keys.add(k);
  };
  addId(liveMatch?.local_player?.player_id);
  liveMatch?.local_player_ids?.forEach(addId);
  session?.local_player_ids?.forEach(addId);
  for (const m of matches) {
    for (const p of m.players || []) {
      if (p.is_local) addId(p.player_id);
    }
  }
  return keys;
}

function isLocalMatchPlayer(p: SessionMatchPlayer, localKeys: ReadonlySet<string>): boolean {
  if (p.is_local) return true;
  const k = canonicalPlayerKey(p.player_id, p.name);
  return Boolean(k && localKeys.has(k));
}

function dedupeMatchPlayers(players: SessionMatchPlayer[]): SessionMatchPlayer[] {
  const byKey = new Map<string, SessionMatchPlayer>();
  for (const p of players) {
    const key = canonicalPlayerKey(p.player_id, p.name);
    if (!key) continue;
    const prev = byKey.get(key);
    if (!prev || (p.stats?.score || 0) > (prev.stats?.score || 0)) {
      byKey.set(key, p);
    }
  }
  return Array.from(byKey.values());
}

function buildLocalMemberRow(
  session: SessionResponse | null,
  liveMatch: CurrentMatchResponse | null,
  matches: SessionMatchDetail[],
  localKeys: ReadonlySet<string>,
): LiveSessionMemberRow | null {
  const playlistId = liveMatch?.playlist_id ?? 0;
  let games = 0;
  let wins = 0;
  let losses = 0;
  let score = 0;
  let goals = 0;
  let assists = 0;
  let saves = 0;
  let shots = 0;
  let demos = 0;
  let lowFives = 0;
  let highFives = 0;
  let latestPlayer: SessionMatchPlayer | undefined;
  let latestPlaylistPlayer: SessionMatchPlayer | undefined;

  for (const m of matches) {
    const deduped = dedupeMatchPlayers(m.players || []);
    const local = deduped.find((p) => isLocalMatchPlayer(p, localKeys));
    if (!local) continue;

    games += 1;
    if (m.result === 'victory') wins += 1;
    else if (m.result === 'defeat') losses += 1;
    else if (local.won === true) wins += 1;
    else if (local.won === false) losses += 1;

    score += local.stats?.score || 0;
    goals += local.stats?.goals || 0;
    assists += local.stats?.assists || 0;
    saves += local.stats?.saves || 0;
    shots += local.stats?.shots || 0;
    demos += local.stats?.demos || 0;
    lowFives += local.low_fives || 0;
    highFives += local.high_fives || 0;
    latestPlayer = local;
    if (playlistId === 0 || m.playlist_id === playlistId) {
      if (!latestPlaylistPlayer || matchPlayerHasRank(local)) {
        latestPlaylistPlayer = local;
      }
    }
  }

  const fs = session?.for_stats;
  if (games === 0 && fs && fs.games > 0) {
    games = fs.games;
    wins = session?.total_wins ?? fs.wins;
    losses = session?.total_losses ?? fs.losses;
    score = fs.total_score || Math.round(fs.avg_score * games);
    goals = fs.total_goals || Math.round(fs.avg_goals * games);
    assists = fs.total_assists || Math.round(fs.avg_assists * games);
    saves = fs.total_saves || Math.round(fs.avg_saves * games);
    shots = fs.total_shots || Math.round(fs.avg_shots * games);
    demos = fs.total_demos_inflicted || Math.round(fs.avg_demos_inflicted * games);
    lowFives = fs.total_low_fives ?? session?.total_low_fives ?? 0;
    highFives = fs.total_high_fives ?? session?.total_high_fives ?? 0;
  } else if (lowFives === 0 && highFives === 0 && fs) {
    lowFives = fs.total_low_fives || 0;
    highFives = fs.total_high_fives || 0;
  }

  if (games === 0 && !liveMatch?.local_player) {
    return null;
  }

  const decided = wins + losses;
  const winRate = decided > 0 ? (wins / decided) * 100 : 0;
  let rank = resolveRankForPlaylist(
    playlistId,
    liveMatch?.local_player,
    session?.local_ranks,
    undefined,
    latestPlaylistPlayer,
  );

  // Reconcile local MMR against authoritative session playlist snapshot (especially on match_ended,
  // where liveMatch.local_player.current_rank still holds the pre-match MMR).
  const sessionPl = playlistId > 0 ? session?.playlists?.[String(playlistId)] : undefined;
  const freshSessionMmr =
    sessionPl && sessionPl.current_mmr > 0
      ? sessionPl.current_mmr
      : liveMatch?.match_ended && latestPlaylistPlayer && latestPlaylistPlayer.mmr > 0
      ? latestPlaylistPlayer.mmr
      : 0;
  if (freshSessionMmr > 0 && (liveMatch?.match_ended || !rank || rank.mmr <= 0)) {
    rank = rank
      ? { ...rank, mmr: freshSessionMmr }
      : {
          playlist_id: playlistId,
          playlist_name: sessionPl?.playlist_name || liveMatch?.playlist_name || '',
          tier: latestPlaylistPlayer?.tier || 0,
          division: latestPlaylistPlayer?.division || 0,
          rank_name: latestPlaylistPlayer?.rank_name || latestPlaylistPlayer?.short_rank || '',
          short_rank: latestPlaylistPlayer?.short_rank,
          mmr: freshSessionMmr,
          matches_played: sessionPl?.matches_played || 0,
        };
  }

  return {
    playerId: liveMatch?.local_player?.player_id || latestPlayer?.player_id || 'local',
    platform: liveMatch?.local_player?.platform || latestPlayer?.platform || '',
    name: 'You',
    isLocal: true,
    isInCurrentMatch: Boolean(liveMatch?.active_match && !liveMatch.match_ended),
    wasInConcludedMatch: Boolean(liveMatch?.match_ended),
    games,
    wins,
    losses,
    winRate,
    score,
    goals,
    assists,
    saves,
    shots,
    demos,
    lowFives,
    highFives,
    avgScore: games > 0 ? score / games : 0,
    avgGoals: games > 0 ? goals / games : 0,
    avgAssists: games > 0 ? assists / games : 0,
    avgSaves: games > 0 ? saves / games : 0,
    avgShots: games > 0 ? shots / games : 0,
    avgDemos: games > 0 ? demos / games : 0,
    shootingPct: shots > 0 ? (goals / shots) * 100 : 0,
    rank,
  };
}

function activeLiveTeammateMap(
  liveMatch: CurrentMatchResponse | null,
  completedGuids: ReadonlySet<string>,
  localKeys: ReadonlySet<string>,
): Map<string, LobbyPlayer> {
  const map = new Map<string, LobbyPlayer>();
  if (!liveMatch || !liveMatch.active_match || liveMatch.match_ended) return map;

  const activeGuid = normalizedGuid(liveMatch.match_guid);
  if (activeGuid && completedGuids.has(activeGuid)) return map;

  const localTeam = liveMatch.local_team ?? liveMatch.local_player?.team_num;
  if (localTeam !== 0 && localTeam !== 1) return map;

  for (const p of liveMatch.teammates || []) {
    if (p.team_num !== localTeam) continue;
    if (p.is_local || isBotPlayer(p.player_id, p.platform, p.is_bot)) continue;
    const key = canonicalPlayerKey(p.player_id, p.name);
    if (!key || localKeys.has(key)) continue;
    map.set(key, p);
  }
  return map;
}

function concludedTeammateKeys(
  liveMatch: CurrentMatchResponse | null,
  matches: SessionMatchDetail[],
  localKeys: ReadonlySet<string>,
): Set<string> {
  const keys = new Set<string>();
  if (!liveMatch?.match_ended) return keys;

  const localTeam = liveMatch.local_team ?? liveMatch.local_player?.team_num;
  if (localTeam === 0 || localTeam === 1) {
    for (const p of liveMatch.teammates || []) {
      if (p.team_num !== localTeam) continue;
      if (p.is_local || isBotPlayer(p.player_id, p.platform, p.is_bot)) continue;
      const key = canonicalPlayerKey(p.player_id, p.name);
      if (key && !localKeys.has(key)) keys.add(key);
    }
  }

  const guid = normalizedGuid(liveMatch.match_guid);
  if (guid) {
    const concluded = matches.find((m) => normalizedGuid(m.match_guid) === guid);
    if (concluded) {
      const mTeam = localTeamOf(concluded);
      for (const p of concluded.players || []) {
        if (p.team_num !== mTeam) continue;
        if (isLocalMatchPlayer(p, localKeys) || isBotPlayer(p.player_id, p.platform, p.is_bot)) continue;
        const key = canonicalPlayerKey(p.player_id, p.name);
        if (key && !localKeys.has(key)) keys.add(key);
      }
    }
  }
  return keys;
}

function mapBackendPartyTeammate(
  pt: PartyTeammateSessionStats,
  playlistId: number,
  activeTeammates: ReadonlyMap<string, LobbyPlayer>,
  concludedMates: ReadonlySet<string>,
): LiveSessionMemberRow {
  const key = canonicalPlayerKey(pt.player_id, pt.name);
  const liveMate = key ? activeTeammates.get(key) : undefined;
  const rank = resolveRankForPlaylist(playlistId, liveMate, pt.ranks, pt.current_rank);
  const isInCurrentMatch = Boolean(pt.is_in_current_match || liveMate);

  return {
    playerId: pt.player_id,
    platform: liveMate?.platform || pt.platform,
    name: liveMate?.name || pt.name,
    isLocal: false,
    isInCurrentMatch,
    wasInConcludedMatch: Boolean(!isInCurrentMatch && key && concludedMates.has(key)),
    games: pt.games_together,
    wins: pt.wins_together,
    losses: pt.losses_together,
    winRate: pt.win_rate,
    score: pt.score,
    goals: pt.goals,
    assists: pt.assists,
    saves: pt.saves,
    shots: pt.shots,
    demos: pt.demos,
    lowFives: pt.low_fives,
    highFives: pt.high_fives,
    avgScore: pt.avg_score,
    avgGoals: pt.avg_goals,
    avgAssists: pt.avg_assists,
    avgSaves: pt.avg_saves,
    avgShots: pt.avg_shots,
    avgDemos: pt.avg_demos,
    shootingPct: pt.shooting_pct,
    rank,
  };
}

function derivePartyTeammatesFallback(
  matches: SessionMatchDetail[],
  playlistId: number,
  activeTeammates: ReadonlyMap<string, LobbyPlayer>,
  concludedMates: ReadonlySet<string>,
  localKeys: ReadonlySet<string>,
): LiveSessionMemberRow[] {
  interface Acc {
    playerId: string;
    platform: string;
    name: string;
    games: number;
    wins: number;
    losses: number;
    score: number;
    goals: number;
    assists: number;
    saves: number;
    shots: number;
    demos: number;
    lowFives: number;
    highFives: number;
    latestPlaylistPlayer?: SessionMatchPlayer;
  }

  const byKey = new Map<string, Acc>();

  for (const m of matches) {
    const deduped = dedupeMatchPlayers(m.players || []);
    const localPlayer = deduped.find((p) => isLocalMatchPlayer(p, localKeys));
    const localTeam =
      localPlayer && (localPlayer.team_num === 0 || localPlayer.team_num === 1)
        ? localPlayer.team_num
        : m.local_team === 0 || m.local_team === 1
        ? m.local_team
        : localTeamOf(m);

    if (localTeam !== 0 && localTeam !== 1) continue;

    for (const p of deduped) {
      if (p.team_num !== localTeam) continue;
      if (isLocalMatchPlayer(p, localKeys)) continue;
      if (isBotPlayer(p.player_id, p.platform, p.is_bot)) continue;

      const key = canonicalPlayerKey(p.player_id, p.name);
      if (!key) continue;

      let acc = byKey.get(key);
      if (!acc) {
        acc = {
          playerId: p.player_id,
          platform: p.platform,
          name: p.name,
          games: 0,
          wins: 0,
          losses: 0,
          score: 0,
          goals: 0,
          assists: 0,
          saves: 0,
          shots: 0,
          demos: 0,
          lowFives: 0,
          highFives: 0,
        };
        byKey.set(key, acc);
      }

      acc.playerId = p.player_id || acc.playerId;
      acc.platform = p.platform || acc.platform;
      acc.name = p.name || acc.name;
      acc.games += 1;
      if (m.result === 'victory') acc.wins += 1;
      else if (m.result === 'defeat') acc.losses += 1;
      else if (p.won === true) acc.wins += 1;
      else if (p.won === false) acc.losses += 1;

      acc.score += p.stats?.score || 0;
      acc.goals += p.stats?.goals || 0;
      acc.assists += p.stats?.assists || 0;
      acc.saves += p.stats?.saves || 0;
      acc.shots += p.stats?.shots || 0;
      acc.demos += p.stats?.demos || 0;
      acc.lowFives += p.low_fives || 0;
      acc.highFives += p.high_fives || 0;
      if (playlistId === 0 || m.playlist_id === playlistId) {
        if (!acc.latestPlaylistPlayer || matchPlayerHasRank(p)) {
          acc.latestPlaylistPlayer = p;
        }
      }
    }
  }

  const rows: LiveSessionMemberRow[] = [];
  for (const [key, acc] of byKey.entries()) {
    const liveMate = activeTeammates.get(key);
    const activeCount = liveMate ? 1 : 0;
    if (acc.games + activeCount < 2) continue;

    const decided = acc.wins + acc.losses;
    const rank = resolveRankForPlaylist(
      playlistId,
      liveMate,
      undefined,
      undefined,
      acc.latestPlaylistPlayer,
    );

    rows.push({
      playerId: liveMate?.player_id || acc.playerId,
      platform: liveMate?.platform || acc.platform,
      name: liveMate?.name || acc.name,
      isLocal: false,
      isInCurrentMatch: Boolean(liveMate),
      wasInConcludedMatch: Boolean(!liveMate && concludedMates.has(key)),
      games: acc.games,
      wins: acc.wins,
      losses: acc.losses,
      winRate: decided > 0 ? (acc.wins / decided) * 100 : 0,
      score: acc.score,
      goals: acc.goals,
      assists: acc.assists,
      saves: acc.saves,
      shots: acc.shots,
      demos: acc.demos,
      lowFives: acc.lowFives,
      highFives: acc.highFives,
      avgScore: acc.games > 0 ? acc.score / acc.games : 0,
      avgGoals: acc.games > 0 ? acc.goals / acc.games : 0,
      avgAssists: acc.games > 0 ? acc.assists / acc.games : 0,
      avgSaves: acc.games > 0 ? acc.saves / acc.games : 0,
      avgShots: acc.games > 0 ? acc.shots / acc.games : 0,
      avgDemos: acc.games > 0 ? acc.demos / acc.games : 0,
      shootingPct: acc.shots > 0 ? (acc.goals / acc.shots) * 100 : 0,
      rank,
    });
  }

  return sortPartyRows(rows);
}

function sortPartyRows(rows: LiveSessionMemberRow[]): LiveSessionMemberRow[] {
  return [...rows].sort((a, b) => {
    if (a.isInCurrentMatch !== b.isInCurrentMatch) return a.isInCurrentMatch ? -1 : 1;
    if (a.wasInConcludedMatch !== b.wasInConcludedMatch) return a.wasInConcludedMatch ? -1 : 1;
    if (b.games !== a.games) return b.games - a.games;
    if (b.wins !== a.wins) return b.wins - a.wins;
    if (b.avgScore !== a.avgScore) return b.avgScore - a.avgScore;
    return a.name.localeCompare(b.name);
  });
}

/**
 * Computes aligned local-player and party-teammate session rows for the live dashboard.
 * Uses backend-authoritative `session.party_teammates` when provided, with deterministic
 * client-side fallback matching the backend `>= 2` same-team session rule.
 */
export function buildLiveSessionPartyStats(
  session: SessionResponse | null,
  liveMatch: CurrentMatchResponse | null,
): LiveSessionPartySummary {
  const matches = dedupeMatchesByGuid(session?.matches || []);
  const completedGuids = new Set(matches.map((m) => normalizedGuid(m.match_guid)).filter(Boolean));
  const localKeys = collectLocalKeys(session, liveMatch, matches);
  const activeTeammates = activeLiveTeammateMap(liveMatch, completedGuids, localKeys);
  const concludedMates = concludedTeammateKeys(liveMatch, matches, localKeys);
  const playlistId = liveMatch?.playlist_id ?? 0;

  const localRow = buildLocalMemberRow(session, liveMatch, matches, localKeys);

  let partyTeammates: LiveSessionMemberRow[];
  if (session?.party_teammates && session.party_teammates.length > 0) {
    partyTeammates = sortPartyRows(
      session.party_teammates.map((pt) =>
        mapBackendPartyTeammate(pt, playlistId, activeTeammates, concludedMates),
      ),
    );
  } else {
    partyTeammates = derivePartyTeammatesFallback(
      matches,
      playlistId,
      activeTeammates,
      concludedMates,
      localKeys,
    );
  }

  return {
    localRow,
    partyTeammates,
    hasParty: partyTeammates.length > 0,
    completedMatches: matches.length || session?.total_matches || 0,
  };
}
