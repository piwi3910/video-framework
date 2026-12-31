import type * as T from './types';

/** An error whose message can be shown to the user as it is. */
export class ApiRequestError extends Error {
  readonly status: number;
  readonly code: string;
  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = 'ApiRequestError';
    this.status = status;
    this.code = code;
  }
}

function isApiError(value: unknown): value is T.ApiError {
  const error = (value as T.ApiError | null)?.error;
  return typeof error === 'object' && error !== null && typeof error.message === 'string' && error.message !== '';
}

async function request<R>(method: string, path: string, body?: unknown): Promise<R> {
  const init: RequestInit = { method, headers: { Accept: 'application/json' } };
  if (body instanceof FormData) init.body = body;
  else if (body !== undefined) {
    init.body = JSON.stringify(body);
    init.headers = { Accept: 'application/json', 'Content-Type': 'application/json' };
  }

  let response: Response;
  try {
    response = await fetch(`/api${path}`, init);
  } catch {
    throw new ApiRequestError(0, 'network', 'The studio server did not answer. Check that it is running, then try again.');
  }

  const text = await response.text();
  let data: unknown;
  let parsed = true;
  try {
    data = text === '' ? undefined : JSON.parse(text);
  } catch {
    parsed = false;
  }
  if (!response.ok) {
    if (parsed && isApiError(data)) throw new ApiRequestError(response.status, data.error.code, data.error.message);
    throw new ApiRequestError(
      response.status,
      'unknown',
      `The studio server answered with status ${response.status} and no explanation. Check that it is running, then try again.`,
    );
  }
  if (!parsed) {
    throw new ApiRequestError(response.status, 'bad_response', 'The studio server sent an answer that is not JSON. Check that /api points to it.');
  }
  return data as R;
}

const get = <R>(path: string) => request<R>('GET', path);
const post = <R>(path: string, body: unknown = {}) => request<R>('POST', path, body);
const patch = <R>(path: string, body: unknown) => request<R>('PATCH', path, body);
const put = <R>(path: string, body: unknown) => request<R>('PUT', path, body);
const del = <R = void>(path: string) => request<R>('DELETE', path);

export type ProjectInput = Partial<Pick<T.Project, 'name' | 'description' | 'style' | 'aspect' | 'language'>>;
export interface ItemInput { kind: T.ItemKind; name: string; parent_id?: T.ID | null; description?: string; rules?: string[] }
export type ItemPatch = Partial<Omit<ItemInput, 'kind'>> & { note?: string };
export interface RunOptions { priority?: number; run_after?: T.Time | null; quality?: T.Quality; takes?: number }
export interface ChatInput { agent: T.AgentRole; target: T.ChatTarget; target_id: T.ID; text: string; marks?: T.Mark[]; picture?: Blob | null; marked?: Blob | null }
export interface ShotInput { title?: string; spec?: T.ShotSpec; item_ids?: T.ID[] }
export type ModelInput = Omit<T.Model, 'id'>;
export type PoolInput = Pick<T.Pool, 'name' | 'slots'>;
export interface JobFilter { project_id?: T.ID; shot_id?: T.ID; item_id?: T.ID; status?: T.JobStatus; limit?: number }
export type JobAction = 'pause' | 'resume' | 'cancel' | 'retry';
export interface ModelTest { ok: boolean; detail: string; ms: number }

function query(filter: JobFilter) {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(filter)) if (value !== undefined && value !== '') params.set(key, String(value));
  const text = params.toString();
  return text ? `?${text}` : '';
}

export const api = {
  projects: () => get<T.Project[]>('/projects'),
  project: (id: T.ID) => get<T.Project>(`/projects/${id}`),
  createProject: (body: ProjectInput) => post<T.Project>('/projects', body),
  updateProject: (id: T.ID, body: ProjectInput) => patch<T.Project>(`/projects/${id}`, body),
  deleteProject: (id: T.ID, slug: string) => del(`/projects/${id}?confirm=${encodeURIComponent(slug)}`),

  items: (projectId: T.ID) => get<T.LibraryItem[]>(`/projects/${projectId}/items`),
  createItem: (projectId: T.ID, body: ItemInput) => post<T.LibraryItem>(`/projects/${projectId}/items`, body),
  item: (id: T.ID) => get<T.LibraryItem>(`/items/${id}`),
  updateItem: (id: T.ID, body: ItemPatch) => patch<T.LibraryItem>(`/items/${id}`, body),
  deleteItem: (id: T.ID) => del(`/items/${id}`),
  itemVersions: (id: T.ID) => get<T.ItemVersion[]>(`/items/${id}/versions`),
  uploadFile: (id: T.ID, role: T.FileRole, file: File) => {
    const form = new FormData();
    form.append('role', role);
    form.append('file', file);
    return post<T.LibraryItem>(`/items/${id}/files`, form);
  },
  deleteFile: (id: T.ID, fileId: T.ID) => del<T.LibraryItem>(`/items/${id}/files/${fileId}`),
  approveItem: (id: T.ID) => post<T.LibraryItem>(`/items/${id}/approve`),
  editPicture: (id: T.ID, fileId: T.ID, body: { note: string; marks?: T.Mark[] } & RunOptions) => post<T.Job>(`/items/${id}/files/${fileId}/edit`, body),
  generatePicture: (id: T.ID, body: { role: T.FileRole; prompt?: string } & RunOptions) => post<T.Job>(`/items/${id}/generate`, body),

  buildSet: (id: T.ID, body: { note?: string } & RunOptions) => post<T.Job>(`/items/${id}/set/build`, body),
  saveSet: (id: T.ID, set: T.SetCode | null) => put<T.LibraryItem>(`/items/${id}/set`, { set }),
  previewSet: (id: T.ID, version_id: T.ID, camera: string) => post<T.AssetFile>(`/items/${id}/set/preview`, { version_id, camera }),
  previewStaging: (shotId: T.ID, staging: T.Staging) => post<T.AssetFile>(`/shots/${shotId}/staging/preview`, { staging }),

  episodes: (projectId: T.ID) => get<T.Episode[]>(`/projects/${projectId}/episodes`),
  createEpisode: (projectId: T.ID, body: { title: string; synopsis?: string }) => post<T.Episode>(`/projects/${projectId}/episodes`, body),
  updateEpisode: (id: T.ID, body: { title?: string; synopsis?: string }) => patch<T.Episode>(`/episodes/${id}`, body),
  deleteEpisode: (id: T.ID) => del(`/episodes/${id}`),
  exports: (episodeId: T.ID) => get<T.Export[]>(`/episodes/${episodeId}/exports`),
  createExport: (episodeId: T.ID, body: { include_unapproved?: boolean; captions?: boolean; music?: boolean } & RunOptions) => post<T.Export>(`/episodes/${episodeId}/exports`, body),
  music: (episodeId: T.ID) => get<T.Music[]>(`/episodes/${episodeId}/music`),
  composeMusic: (episodeId: T.ID, body: { brief?: string; seconds?: number } & RunOptions) => post<T.Music>(`/episodes/${episodeId}/music`, body),
  chooseMusic: (id: T.ID) => post<T.Music>(`/music/${id}/choose`),
  deleteMusic: (id: T.ID) => del(`/music/${id}`),
  scenes: (episodeId: T.ID) => get<T.Scene[]>(`/episodes/${episodeId}/scenes`),
  createScene: (episodeId: T.ID, body: { title: string; description?: string }) => post<T.Scene>(`/episodes/${episodeId}/scenes`, body),
  updateScene: (id: T.ID, body: { title?: string; description?: string }) => patch<T.Scene>(`/scenes/${id}`, body),
  deleteScene: (id: T.ID) => del(`/scenes/${id}`),
  planEpisode: (id: T.ID, body: { idea: string; seconds: number } & RunOptions) => post<T.Job>(`/episodes/${id}/plan`, body),
  writeScene: (id: T.ID, body: { brief: string; shots?: number } & RunOptions) => post<T.Job>(`/scenes/${id}/write`, body),
  runScene: (id: T.ID, body: RunOptions) => post<T.Job[]>(`/scenes/${id}/run`, body),

  runEpisode: (id: T.ID, body: RunOptions) => post<T.Job[]>(`/episodes/${id}/run`, body),

  thread: (projectId: T.ID, agent: T.AgentRole, targetId: T.ID) => get<T.Message[]>(`/projects/${projectId}/chat/${agent}/${targetId}`),
  say: (projectId: T.ID, { marks, picture, marked, ...rest }: ChatInput) => {
    const form = new FormData();
    for (const [key, value] of Object.entries(rest)) form.append(key, value);
    if (marks?.length) form.append('marks', JSON.stringify(marks));
    if (picture) form.append('picture', picture, 'picture.jpg');
    if (marked) form.append('marked', marked, 'marked.jpg');
    return post<T.Message[]>(`/projects/${projectId}/chat`, form);
  },
  applyMessage: (id: T.ID, quality?: T.Quality) => post<T.Message>(`/messages/${id}/apply`, quality ? { quality } : {}),

  shots: (sceneId: T.ID) => get<T.Shot[]>(`/scenes/${sceneId}/shots`),
  createShot: (sceneId: T.ID, body: ShotInput & { title: string }) => post<T.Shot>(`/scenes/${sceneId}/shots`, body),
  shot: (id: T.ID) => get<T.Shot>(`/shots/${id}`),
  updateShot: (id: T.ID, body: ShotInput) => patch<T.Shot>(`/shots/${id}`, body),
  deleteShot: (id: T.ID) => del(`/shots/${id}`),
  updateRefs: (id: T.ID) => post<T.Shot>(`/shots/${id}/update-refs`),
  runShot: (id: T.ID, body: RunOptions) => post<T.Job[]>(`/shots/${id}/run`, body),
  takes: (shotId: T.ID) => get<T.Take[]>(`/shots/${shotId}/takes`),
  approveTake: (id: T.ID) => post<T.Shot>(`/takes/${id}/approve`),
  deleteTake: (id: T.ID) => del(`/takes/${id}`),
  soundTake: (id: T.ID) => post<T.Job>(`/takes/${id}/sound`),
  rejectTake: (id: T.ID, reason: string) => post<T.Job[]>(`/takes/${id}/reject`, { reason }),

  jobs: (filter: JobFilter) => get<T.Job[]>(`/jobs${query(filter)}`),
  job: (id: T.ID) => get<T.Job>(`/jobs/${id}`),
  updateJob: (id: T.ID, body: RunOptions) => patch<T.Job>(`/jobs/${id}`, body),
  jobAction: (id: T.ID, action: JobAction) => post<T.Job>(`/jobs/${id}/${action}`),
  queue: () => get<T.QueueState>('/queue'),
  setQueuePaused: (paused: boolean) => post<T.QueueState>(paused ? '/queue/pause' : '/queue/resume'),

  posting: (episodeId: T.ID) => get<T.PostingState>(`/episodes/${episodeId}/posting`),
  makePosting: (episodeId: T.ID, body: RunOptions = {}) => post<T.Job>(`/episodes/${episodeId}/posting`, body),
  finish: (episodeId: T.ID) => get<T.FinishState>(`/episodes/${episodeId}/finish`),
  startFinish: (episodeId: T.ID, replaceApproved: boolean) => post<T.Finish>(`/episodes/${episodeId}/finish`, { replace_approved: replaceApproved }),
  stopFinish: (episodeId: T.ID) => post<T.Finish>(`/episodes/${episodeId}/finish/stop`),
  backup: () => get<T.Backup>('/backup'),
  backupNow: () => post<T.Backup>('/backup', {}),
  moves: () => get<T.Move[]>('/moves'),
  makeSheet: (id: T.ID, body: RunOptions = {}) => post<T.Job[]>(`/items/${id}/sheet`, body),
  pools: () => get<T.Pool[]>('/pools'),
  createPool: (body: PoolInput) => post<T.Pool>('/pools', body),
  updatePool: (id: T.ID, body: Partial<PoolInput> & { problem?: string }) => patch<T.Pool>(`/pools/${id}`, body),
  deletePool: (id: T.ID) => del(`/pools/${id}`),
  models: () => get<T.Model[]>('/models'),
  createModel: (body: ModelInput) => post<T.Model>('/models', body),
  updateModel: (id: T.ID, body: Partial<ModelInput>) => patch<T.Model>(`/models/${id}`, body),
  deleteModel: (id: T.ID) => del(`/models/${id}`),
  testModel: (id: T.ID) => post<ModelTest>(`/models/${id}/test`),
  agents: () => get<T.Agent[]>('/agents'),
  updateAgent: (role: T.AgentRole, body: Partial<Pick<T.Agent, 'model_id' | 'instructions' | 'max_attempts'>>) => patch<T.Agent>(`/agents/${role}`, body),
  projectAgents: (projectId: T.ID) => get<T.AgentOverride[]>(`/projects/${projectId}/agents`),
  setProjectAgent: (projectId: T.ID, role: T.AgentRole, body: Pick<T.AgentOverride, 'model_id' | 'instructions'>) =>
    put<T.AgentOverride>(`/projects/${projectId}/agents/${role}`, body),
};
