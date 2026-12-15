import { useState, useEffect, useCallback, type SetStateAction } from 'react';
import { PlayerSummary, PlayerSearchResponse, GlobalSpotlights } from '../types/api';
import { useAreaFilters } from '../context/DashboardContext';
import { normalizeActiveModeKey } from '../utils/broadcast';
import { isDemoMode, SAMPLE_PLAYERS } from '../utils/sampleData';

export type PlayerSortField =
  | 'last_seen'
  | 'total_matches'
  | 'win_rate'
  | 'vs_win_rate'
  | 'player_name'
  | 'platform'
  | 'mmr'
  | 'against_wr'
  | 'with_pts'
  | 'vs_pts'
  | 'fives'
  | 'low_fives'
  | 'high_fives';
export type SortOrder = 'asc' | 'desc';
export type RoleFilter = 'all' | 'frequent' | 'teammate' | 'opponent' | 'synergy';

export interface UsePlayerSearchOptions {
  initialRole?: RoleFilter;
  initialSort?: PlayerSortField;
  initialOrder?: SortOrder;
  limit?: number;
}

export function usePlayerSearch(options: UsePlayerSearchOptions = {}) {
  const playersFilters = useAreaFilters('players');
  const contextPlaylist = normalizeActiveModeKey(playersFilters.playlist);
  const dateRangeQueryParams = playersFilters.dateRangeQueryParams;

  const [query, setQuery] = useState<string>('');
  const [debouncedQuery, setDebouncedQuery] = useState<string>('');
  const [platform, setPlatform] = useState<string>('all');
  const [playlistState, setPlaylistState] = useState<{ source: string; value: string }>({
    source: contextPlaylist,
    value: contextPlaylist,
  });
  if (playlistState.source !== contextPlaylist) {
    setPlaylistState({ source: contextPlaylist, value: contextPlaylist });
  }
  const playlist =
    playlistState.source === contextPlaylist ? playlistState.value : contextPlaylist;

  const setPlaylist = useCallback(
    (next: string) => {
      const normalized = normalizeActiveModeKey(next);
      setPlaylistState({ source: contextPlaylist, value: normalized });
      playersFilters.setPlaylist(normalized);
    },
    [contextPlaylist, playersFilters],
  );

  const [role, setRole] = useState<RoleFilter>(options.initialRole ?? 'all');
  const [sort, setSort] = useState<PlayerSortField>(options.initialSort ?? 'last_seen');
  const [order, setOrder] = useState<SortOrder>(options.initialOrder ?? 'desc');
  const [limit] = useState<number>(options.limit ?? 24);

  const filterKey = [
    debouncedQuery,
    platform,
    playlist,
    role,
    sort,
    order,
    dateRangeQueryParams.from ?? '',
    dateRangeQueryParams.to ?? '',
  ].join('\x1f');

  const [pagination, setPagination] = useState<{ filterKey: string; page: number }>({
    filterKey,
    page: 1,
  });
  if (pagination.filterKey !== filterKey) {
    setPagination({ filterKey, page: 1 });
  }
  const page = pagination.filterKey === filterKey ? pagination.page : 1;

  const setPage = useCallback(
    (value: SetStateAction<number>) => {
      setPagination((prev) => {
        const currentPage = prev.filterKey === filterKey ? prev.page : 1;
        const nextPage = typeof value === 'function' ? value(currentPage) : value;
        return { filterKey, page: nextPage };
      });
    },
    [filterKey],
  );

  const [players, setPlayers] = useState<PlayerSummary[]>([]);
  const [total, setTotal] = useState<number>(0);
  const [spotlights, setSpotlights] = useState<GlobalSpotlights | null>(null);
  const [isLoading, setIsLoading] = useState<boolean>(false);
  const [error, setError] = useState<string | null>(null);

  // 300ms Debounce effect
  useEffect(() => {
    if (query === debouncedQuery) {
      return;
    }
    const timer = setTimeout(() => {
      setDebouncedQuery(query);
    }, 300);
    return () => clearTimeout(timer);
  }, [query, debouncedQuery]);

  useEffect(() => {
    const abortController = new AbortController();
    const offset = (page - 1) * limit;

    // Map UI sort field to backend query parameter
    let backendSort = 'last_seen';
    if (sort === 'total_matches') backendSort = 'match_count';
    else if (sort === 'player_name') backendSort = 'name';
    else if (sort === 'platform') backendSort = 'platform';
    else if (sort === 'win_rate') backendSort = 'win_rate';
    else if (sort === 'mmr') backendSort = 'mmr';
    else if (sort === 'against_wr' || sort === 'vs_win_rate') backendSort = 'opponent_wr';
    else if (sort === 'with_pts') backendSort = 'with_pts';
    else if (sort === 'vs_pts') backendSort = 'vs_pts';
    else if (sort === 'fives') backendSort = 'fives';
    else if (sort === 'low_fives') backendSort = 'low_fives';
    else if (sort === 'high_fives') backendSort = 'high_fives';

    async function executeSearch() {
      setIsLoading(true);
      setError(null);
      try {
        const params = new URLSearchParams({
          limit: limit.toString(),
          offset: offset.toString(),
        });
        if (debouncedQuery.trim()) params.set('query', debouncedQuery.trim());
        if (platform !== 'all') params.set('platform', platform);
        params.set('playlist', playlist);
        if (role !== 'all') params.set('role', role);
        if (dateRangeQueryParams.from) params.set('from', dateRangeQueryParams.from);
        if (dateRangeQueryParams.to) params.set('to', dateRangeQueryParams.to);
        if (backendSort) params.set('sort', backendSort);
        if (order) params.set('order', order);

        const res = await fetch(`/api/players?${params.toString()}`, {
          signal: abortController.signal,
        });
        if (!res.ok) throw new Error(`HTTP ${res.status}: ${res.statusText}`);

        const data = await res.json();
        if (Array.isArray(data)) {
          if (data.length === 0 && isDemoMode() && !debouncedQuery.trim() && platform === 'all') {
            setPlayers(SAMPLE_PLAYERS);
            setTotal(SAMPLE_PLAYERS.length);
          } else {
            setPlayers(data);
            setTotal(data.length);
          }
          setSpotlights(null);
        } else {
          const resp = data as PlayerSearchResponse;
          if (
            (!resp.players || resp.players.length === 0) &&
            isDemoMode() &&
            !debouncedQuery.trim() &&
            platform === 'all'
          ) {
            setPlayers(SAMPLE_PLAYERS);
            setTotal(SAMPLE_PLAYERS.length);
            setSpotlights(null);
          } else {
            setPlayers(resp.players || []);
            setTotal(resp.total || 0);
            setSpotlights(resp.spotlights ?? null);
          }
        }
      } catch (err) {
        if (!abortController.signal.aborted) {
          if (isDemoMode()) {
            setPlayers(SAMPLE_PLAYERS);
            setTotal(SAMPLE_PLAYERS.length);
          } else {
            setError(err instanceof Error ? err.message : 'Error fetching players');
          }
        }
      } finally {
        if (!abortController.signal.aborted) {
          setIsLoading(false);
        }
      }
    }

    executeSearch();
    return () => abortController.abort();
  }, [
    debouncedQuery,
    platform,
    playlist,
    role,
    sort,
    order,
    page,
    limit,
    dateRangeQueryParams.from,
    dateRangeQueryParams.to,
  ]);

  const toggleSort = (field: PlayerSortField) => {
    if (sort === field) {
      setOrder((prev) => (prev === 'asc' ? 'desc' : 'asc'));
    } else {
      setSort(field);
      setOrder(field === 'player_name' ? 'asc' : 'desc');
    }
  };

  return {
    query,
    setQuery,
    platform,
    setPlatform,
    playlist,
    setPlaylist,
    role,
    setRole,
    sort,
    setSort,
    order,
    setOrder,
    toggleSort,
    page,
    setPage,
    limit,
    players,
    total,
    spotlights,
    isLoading,
    error,
    totalPages: Math.max(1, Math.ceil(total / limit)),
  };
}
