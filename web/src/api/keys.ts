import type { QueryKey } from '@tanstack/react-query';
import type { JobFilter } from './client';
import type { ChangeEvent, ID } from './types';

export const keys = {
  projects: ['projects'] as const,
  project: (id: ID) => ['projects', id] as const,
  items: (projectId: ID) => ['projects', projectId, 'items'] as const,
  episodes: (projectId: ID) => ['projects', projectId, 'episodes'] as const,
  projectAgents: (projectId: ID) => ['projects', projectId, 'agents'] as const,
  item: (id: ID) => ['items', id] as const,
  setPreview: (versionId: ID, camera: string) => ['set-preview', versionId, camera] as const,
  itemVersions: (id: ID) => ['items', id, 'versions'] as const,
  exports: (episodeId: ID) => ['exports', episodeId] as const,
  music: (episodeId: ID) => ['music', episodeId] as const,
  posting: (episodeId: ID) => ['posting', episodeId] as const,
  finish: (episodeId: ID) => ['finish', episodeId] as const,
  backup: ['backup'] as const,
  moves: ['moves'] as const,
  scenes: (episodeId: ID) => ['episodes', episodeId, 'scenes'] as const,
  shots: (sceneId: ID) => ['scenes', sceneId, 'shots'] as const,
  shot: (id: ID) => ['shots', id] as const,
  takes: (shotId: ID) => ['shots', shotId, 'takes'] as const,
  thread: (agent: string, targetId: ID) => ['chat', targetId, agent] as const,
  jobs: (filter: JobFilter) => ['jobs', 'list', filter] as const,
  job: (id: ID) => ['jobs', 'one', id] as const,
  queue: ['queue'] as const,
  pools: ['pools'] as const,
  models: ['models'] as const,
  agents: ['agents'] as const,
};

export interface Invalidation { queryKey: QueryKey; exact?: boolean }

/** Which cached queries a change makes stale. Keys match by prefix unless `exact` is set. */
export function invalidationsFor(event: ChangeEvent): Invalidation[] {
  const { type, id, project_id } = event;
  const inProject = (part: 'items' | 'episodes' | 'agents'): Invalidation =>
    // Without a project id, fall back to everything under every project.
    ({ queryKey: project_id ? ['projects', project_id, part] : keys.projects });

  switch (type) {
    case 'project':
      return [{ queryKey: keys.projects, exact: true }, { queryKey: keys.project(id), exact: true }];
    case 'item':
      // Approving an item makes the shots that pin an older version outdated.
      return [{ queryKey: keys.item(id) }, inProject('items'), { queryKey: ['set-preview'] }, { queryKey: ['shots'] }, { queryKey: ['scenes'] }];
    case 'episode':
      return [inProject('episodes')];
    case 'scene':
      return [{ queryKey: ['episodes'] }, { queryKey: keys.shots(id) }, { queryKey: ['exports'] }];
    case 'shot':
      // Pinning a shot also changes used_by_shots on library items.
      return [{ queryKey: keys.shot(id) }, { queryKey: ['scenes'] }, inProject('items'), { queryKey: ['exports'] }];
    case 'take':
      return [{ queryKey: ['shots'] }, { queryKey: ['scenes'] }, { queryKey: ['exports'] }];
    case 'message':
      return [{ queryKey: ['chat', id] }];
    case 'export':
      return [{ queryKey: ['exports'] }];
    case 'music':
      // An export is outdated when another track is chosen.
      return [{ queryKey: ['music'] }, { queryKey: ['exports'] }];
    case 'job':
      return [{ queryKey: ['jobs'] }, { queryKey: keys.queue }];
    case 'queue':
      return [{ queryKey: keys.queue }, { queryKey: keys.pools }];
    case 'model':
      return [{ queryKey: keys.models }, { queryKey: keys.pools }, { queryKey: keys.queue }];
    case 'agent':
      return project_id ? [inProject('agents')] : [{ queryKey: keys.agents }];
    default:
      return []; // a newer server may send types this build does not know
  }
}
