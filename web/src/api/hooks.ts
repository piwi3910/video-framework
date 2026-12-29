import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { QueryKey } from '@tanstack/react-query';
import { notify } from '../ui/toast';
import { api } from './client';
import { keys } from './keys';
import type { ID } from './types';

export const useProject = (id: ID) => useQuery({ queryKey: keys.project(id), queryFn: () => api.project(id) });
export const useItems = (projectId: ID) => useQuery({ queryKey: keys.items(projectId), queryFn: () => api.items(projectId) });
export const useEpisodes = (projectId: ID) => useQuery({ queryKey: keys.episodes(projectId), queryFn: () => api.episodes(projectId) });
export const useScenes = (episodeId: ID) => useQuery({ queryKey: keys.scenes(episodeId), queryFn: () => api.scenes(episodeId) });
export const useModels = () => useQuery({ queryKey: keys.models, queryFn: api.models });
export const usePools = () => useQuery({ queryKey: keys.pools, queryFn: api.pools });
export const useAgents = () => useQuery({ queryKey: keys.agents, queryFn: api.agents });

/**
 * A change on the server. Refetches `stale` before it resolves, so a dialog closes on fresh data
 * even when the live connection is down. Set `shown` when the caller displays the error.
 */
export function useAction<V, R>(run: (variables: V) => Promise<R>, options: {
  stale: QueryKey[] | ((result: R) => QueryKey[]);
  done?: string | ((result: R) => string);
  shown?: boolean;
}) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: run,
    meta: { shown: options.shown ?? false },
    onSuccess: async (result) => {
      const stale = typeof options.stale === 'function' ? options.stale(result) : options.stale;
      await Promise.all(stale.map((queryKey) => client.invalidateQueries({ queryKey })));
      if (options.done) notify('good', typeof options.done === 'function' ? options.done(result) : options.done);
    },
  });
}
