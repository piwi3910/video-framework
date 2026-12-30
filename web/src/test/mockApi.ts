// A small in-memory server for tests. It never reaches the shipped bundle.
import type {
  Agent, AgentOverride, AssetFile, Episode, Export, FileRole, ItemKind, ItemVersion, Job, LibraryItem, Message, Model, Music, Pool, Project, Scene, SetCode, Shot, Take, Backup, FinishState, PostingState } from '../api/types';

const T0 = '2026-12-29T10:00:00Z';
const at = (minutes: number) => new Date(Date.parse(T0) + minutes * 60_000).toISOString();

export const picture = (id: string, role: FileRole, name = `${id}.png`, mime = 'image/png'): AssetFile => ({ id, role, name, mime, size: 1_840_000, sha256: 'ab12', url: `/api/files/${id}` });

function version(item: string, number: number, status: 'draft' | 'approved', description: string, rules: string[] = [], files: AssetFile[] = [], note = ''): ItemVersion {
  return { id: `${item}_v${number}`, item_id: item, number, status, description, rules, files, note, created_at: at(number), set: null };
}
function item(id: string, kind: ItemKind, name: string, versions: ItemVersion[], extra: Partial<LibraryItem> = {}): LibraryItem {
  const approved = versions.filter((v) => v.status === 'approved').at(-1) ?? null;
  return { id, project_id: 'p1', kind, name, parent_id: null, latest: versions.at(-1)!, approved, version_count: versions.length, used_by_shots: 0, created_at: T0, ...extra };
}
function job(id: string, extra: Partial<Job>): Job {
  return {
    id, project_id: 'p1', shot_id: 's1', take_id: 't2', item_id: null, type: 'render', agent: 'renderer', title: id, status: 'succeeded', priority: 0, run_after: null,
    attempts: 1, max_attempts: 3, depends_on: [], model_id: 'm2', model_name: 'MiniMax-H3-video', pool_id: 'pool1', progress: 1, error: '', input: { seed: 41 }, output: null,
    created_at: at(20), started_at: at(20), finished_at: at(21), ...extra,
  };
}

export const kitchenSet: SetCode = {
  room: { width: 4, depth: 3, height: 2.6, wall_color: '#dfe3d6', floor_color: '#a98863', ceiling_color: '#f3f1ea' },
  openings: [{ name: 'tall window', kind: 'sash_window', wall: 'right', center: 1.5, bottom: 0.8, width: 1, height: 1.5 }],
  objects: [{ name: 'counter', shape: 'counter', at: [2, 2.7, 0], size: [3, 0.6, 0.9], color: '#efe4c8' }],
  lights: [],
  marks: [{ name: 'at the sink', at: [2, 2], look_at: [2, 3], pose: 'stand' }, { name: 'door', at: [0.6, 0.6], look_at: [2, 2], pose: 'stand' }],
  cameras: [{ name: 'wide', at: [1.5, -1, 1.5], look_at: [2, 2, 1.1], lens: 28 }, { name: 'push in', at: [1, 0.4, 1.5], look_at: [2, 2.6, 1.2], lens: 35, move: { at: [1.6, 1.2, 1.5], look_at: [2, 2.6, 1.2] } }],
};

export function exported(number: number, extra: Partial<Export> = {}): Export {
  return {
    id: `x${number}`, episode_id: 'e1', job_id: `jx${number}`, number, status: 'done', include_unapproved: true, shots: [{ shot_id: 's1', take_id: 't2', title: 'The letter', start_s: 0, duration_s: 6.5 }, { shot_id: 's2', take_id: 't3', title: 'Out to the cliff', start_s: 6.5, duration_s: 60 }],
    missing: [], captions: true, uncaptioned: [], subtitles: { ...picture(`srt${number}`, 'other', `1-the-letter-v${number}.srt`, 'application/x-subrip'), size: 900 }, music_id: '', duration_s: 66.5, media: { ...picture(`export${number}`, 'other', `1-the-letter-v${number}.mp4`, 'video/mp4'), size: 48_200_000 }, error: '', outdated: false, created_at: at(number), ...extra,
  };
}

export function song(number: number, extra: Partial<Music> = {}): Music {
  return {
    id: `m${number}`, episode_id: 'e1', job_id: `jm${number}`, number, status: 'done', brief: 'Slow piano', caption: 'Quiet underscore. Instrumental, no vocals, 72 BPM.', seconds: 68,
    media: picture(`song${number}`, 'audio', `music-${number}.mp3`, 'audio/mpeg'), chosen: false, error: '', created_at: at(number), ...extra,
  };
}

export function createMockDb() {
  const versions: Record<string, ItemVersion[]> = {
    mara: [
      version('mara', 1, 'approved', 'A woman in her sixties with short grey hair.', ['Hair is short and grey']),
      version('mara', 2, 'approved', 'A woman of 62 with short silver hair, a straight nose and a thin scar on the left cheek.', ['The scar is on the left cheek', 'Hair is short and silver', 'Eyes are brown'], [picture('mara_front', 'front'), picture('mara_side', 'side')], 'Added the scar'),
    ],
    coat: [version('coat', 1, 'approved', 'A red wool coat, knee length, four black buttons.', ['Four black buttons'], [picture('coat_front', 'front')])],
    ring: [version('ring', 1, 'draft', 'A thin gold ring with a small green stone.', [], [picture('ring_detail', 'detail')])],
    house: [
      version('house', 1, 'approved', 'A stone lighthouse keeper\u2019s house on a cliff.', ['The door is blue'], [picture('house_front', 'front')]),
      version('house', 2, 'draft', 'A white stone lighthouse keeper\u2019s house on a cliff, at dusk.', ['The door is blue', 'Two windows on the ground floor'], [picture('house_front', 'front')]),
    ],
    kitchen: [version('kitchen', 1, 'draft', '')],
    voice: [version('voice', 1, 'approved', 'Low, calm, a little hoarse.', [], [picture('voice_audio', 'audio', 'mara-calm.wav', 'audio/wav')])],
  };
  const ref = (item_id: string, item_name: string, kind: ItemKind, version_number: number, outdated = false) => ({ item_id, version_id: `${item_id}_v${version_number}`, item_name, kind, version_number, outdated });
  const takes: Take[] = [
    {
      quality: 'final', voice: null, sound: null, upscaled: null, id: 't2', shot_id: 's1', number: 2, status: 'rejected', prompt: 'Medium close-up. A woman of 62 with short silver hair opens a letter by the window.', seed: 41, change: 'Named the coat colour first in the prompt', media: picture('take2', 'other', 'take-2.png'), created_at: at(20),
      findings: [
        { code: 'camera_static', severity: 'warn', detail: 'The camera hardly moves. The shot asks for a slow push in.', source: 'reviewer' },
        { code: 'outfit_colour', severity: 'fail', detail: 'The coat is blue. The library says it is red.', source: 'rule_checker' },
      ],
    },
    { quality: 'final', voice: null, sound: null, upscaled: null, id: 't1', shot_id: 's1', number: 1, status: 'rejected', prompt: 'A woman opens a letter.', seed: 40, change: '', media: picture('take1', 'other', 'take-1.png'), created_at: at(5), findings: [{ code: 'hand_count', severity: 'fail', detail: 'Three hands are visible.', source: 'reviewer' }] },
  ];
  const shots: Shot[] = [
    {
      id: 's1', scene_id: 'sc1', episode_id: 'e1', number: 1, title: 'The letter', status: 'needs_you', approved_take_id: null, latest_take: takes[0]!, take_count: 2,
      spec: { action: 'Mara opens the letter by the window and stops at the second line.', framing: 'Medium close-up', camera: 'Slow push in', sound: 'Rain on glass', duration_s: 6, dialogue: [{ speaker_item_id: 'mara', line: 'He knew. All this time.', manner: 'Quietly' }] },
      refs: [ref('mara', 'Mara', 'character', 1, true), ref('coat', 'Red coat', 'outfit', 1)],
    },
    { id: 's2', scene_id: 'sc1', episode_id: 'e1', number: 2, title: 'Out to the cliff', status: 'working', approved_take_id: null, latest_take: null, take_count: 0, spec: { action: 'She walks out.', framing: 'Wide', camera: 'Static', sound: 'Wind', duration_s: 4.5, dialogue: [] }, refs: [ref('mara', 'Mara', 'character', 2), ref('house', 'Lighthouse', 'place', 1)] },
    { id: 's3', scene_id: 'sc1', episode_id: 'e1', number: 3, title: 'The light goes on', status: 'draft', approved_take_id: null, latest_take: null, take_count: 0, spec: { action: '', framing: '', camera: '', sound: '', duration_s: 5, dialogue: [] }, refs: [] },
  ];
  return {
    projects: [
      { id: 'p1', slug: 'the-last-light', name: 'The last light', description: 'A lighthouse keeper finds letters that were never sent.', style: 'Muted 35 mm film', aspect: '16:9', language: 'en', created_at: T0, updated_at: T0 },
      { id: 'p2', slug: 'market-street', name: 'Market street', description: '', style: '', aspect: '9:16', language: '', created_at: T0, updated_at: T0 },
    ] as Project[],
    versions,
    items: [
      item('mara', 'character', 'Mara', versions.mara!, { used_by_shots: 2 }),
      item('coat', 'outfit', 'Red coat', versions.coat!, { parent_id: 'mara', used_by_shots: 1 }),
      item('ring', 'jewellery', 'Green ring', versions.ring!, { parent_id: 'mara' }),
      item('voice', 'voice', 'Mara, calm', versions.voice!, { parent_id: 'mara' }),
      item('house', 'place', 'Lighthouse', versions.house!, { used_by_shots: 1 }),
      item('kitchen', 'place', 'Kitchen', versions.kitchen!, { parent_id: 'house' }),
    ],
    episodes: [{ id: 'e1', project_id: 'p1', number: 1, title: 'The letter', synopsis: 'Mara finds the first letter behind the lamp.' }] as Episode[],
    scenes: [{ id: 'sc1', episode_id: 'e1', number: 1, title: 'Kitchen, evening', description: 'Rain. Mara is alone with the letter.' }, { id: 'sc2', episode_id: 'e1', number: 2, title: 'The cliff path', description: '' }] as Scene[],
    shots, takes,
    exports: [] as Export[],
    music: [] as Music[],
    jobs: [
      job('j6', { shot_id: 's2', take_id: 't3', type: 'review', agent: 'reviewer', title: 'Review take 1 of shot 2', status: 'waiting', depends_on: ['j5'], model_name: 'Qwen-VL-32B', progress: 0, started_at: null, finished_at: null, created_at: at(31) }),
      job('j5', { shot_id: 's2', take_id: 't3', title: 'Render take 1 of shot 2', status: 'running', progress: 0.42, finished_at: null, created_at: at(30), started_at: at(30) }),
      job('j4', { type: 'decide', agent: null, title: 'Decide on take 2', depends_on: ['j3'], model_name: '', model_id: null, created_at: at(23), output: { decision: 'needs_you' } }),
      job('j3', { type: 'review', agent: 'reviewer', title: 'Review take 2', depends_on: ['j2'], model_name: 'Qwen-VL-32B', created_at: at(22) }),
      job('j2', { title: 'Render take 2', created_at: at(21) }),
      job('j1', { shot_id: null, take_id: null, item_id: 'ring', type: 'picture', agent: 'casting', title: 'Front picture of Green ring', status: 'failed', attempts: 3, model_name: 'Qwen-Image', error: 'ComfyUI answered 500: out of memory while loading the model', created_at: at(2) }),
    ],
    pools: [{ id: 'pool1', name: 'R9700', slots: 1, running: 1, loaded_model_id: 'm2' }, { id: 'pool2', name: 'CPU', slots: 4, running: 0, loaded_model_id: null }] as Pool[],
    models: [
      { id: 'm1', name: 'Qwen3-32B', adapter: 'openai', base_url: 'http://127.0.0.1:8000/v1', model: 'qwen3-32b', capabilities: ['text'], pool_id: 'pool1', options: {}, enabled: true, replicas: [] },
      { id: 'm2', name: 'MiniMax-H3-video', adapter: 'comfyui', base_url: 'http://127.0.0.1:8188', model: '', capabilities: ['video'], pool_id: 'pool1', options: { workflow: 'h3.json' }, enabled: true, replicas: [] },
      { id: 'm3', name: 'Qwen-VL-32B', adapter: 'openai', base_url: 'http://127.0.0.1:8001/v1', model: 'qwen-vl-32b', capabilities: ['text', 'vision'], pool_id: 'pool1', options: {}, enabled: true, replicas: [] },
      { id: 'm4', name: 'Old writer', adapter: 'openai', base_url: 'http://127.0.0.1:8002/v1', model: 'old', capabilities: ['text'], pool_id: 'pool2', options: {}, enabled: false, replicas: [] },
    ] as Model[],
    agents: [
      { role: 'writer', name: 'Writer', description: 'Turns a brief into shots.', needs: 'text', model_id: 'm1', instructions: 'Write one action per shot.', max_attempts: 3 },
      { role: 'renderer', name: 'Renderer', description: 'Makes the video of a take.', needs: 'video', model_id: 'm2', instructions: '', max_attempts: 2 },
      { role: 'reviewer', name: 'Reviewer', description: 'Describes what is in a take, without seeing the prompt.', needs: 'vision', model_id: 'm3', instructions: 'Describe only what you see.', max_attempts: 3 },
    ] as Agent[],
    overrides: [] as AgentOverride[],
    messages: [] as Message[],
    backup: { on: true, running: false, at: at(0), files: 147, bytes: 471859200, error: '' } as Backup,
    posting: { posting: null, job: null } as PostingState,
    finish: { finish: null } as FinishState,
    paused: false,
  };
}
export type MockDb = ReturnType<typeof createMockDb>;

interface Answer { status: number; body?: unknown }
const ok = (body: unknown, status = 200): Answer => ({ status, body });
const fail = (status: number, code: string, message: string): Answer => ({ status, body: { error: { code, message } } });

export function handle(db: MockDb, method: string, url: string, body: any): Answer {
  const { pathname, searchParams } = new URL(url, 'http://studio');
  const [, , a = '', id = '', b = '', c = ''] = pathname.split('/');
  const route = `${method} ${a}${id && '/:id'}${b && `/${b}`}${c && '/:sub'}`;
  const one = <R extends { id: string }>(list: R[]) => list.find((entry) => entry.id === id);

  /** Editing an approved item starts a new draft with the same content. */
  function draftOf(entry: LibraryItem): ItemVersion {
    if (entry.latest.status === 'draft') return entry.latest;
    const next = { ...entry.latest, id: `${entry.id}_v${entry.latest.number + 1}`, number: entry.latest.number + 1, status: 'draft' as const, note: '' };
    db.versions[entry.id]!.push(next);
    entry.latest = next;
    entry.version_count++;
    return next;
  }

  if (method === 'GET' && b === 'chat') return ok(db.messages.filter((m) => m.agent === c && m.target_id === pathname.split('/')[6]));
  switch (route) {
    case 'GET projects': return ok(db.projects);
    case 'POST projects': {
      const project = { ...db.projects[0]!, description: '', ...body, id: `p${db.projects.length + 1}` };
      db.projects.push(project);
      return ok(project, 201);
    }
    case 'GET projects/:id': return one(db.projects) ? ok(one(db.projects)) : fail(404, 'not_found', 'There is no project with this id.');
    case 'GET projects/:id/items': return ok(db.items.filter((i) => i.project_id === id));
    case 'GET projects/:id/episodes': return ok(db.episodes.filter((e) => e.project_id === id));
    case 'GET projects/:id/agents': return ok(db.overrides);
    case 'PUT projects/:id/agents/:sub': {
      const override = { role: c, ...body } as AgentOverride;
      db.overrides = [...db.overrides.filter((o) => o.role !== c), override];
      return ok(override);
    }
    case 'GET items/:id': return one(db.items) ? ok(one(db.items)) : fail(404, 'not_found', 'There is no item with this id.');
    case 'GET items/:id/versions': return ok([...db.versions[id]!].reverse());
    case 'PATCH items/:id': {
      const entry = one(db.items)!;
      const { name, parent_id, ...content } = body;
      if (name !== undefined) entry.name = name;
      if (parent_id !== undefined) entry.parent_id = parent_id;
      if (Object.keys(content).length) Object.assign(draftOf(entry), content);
      return ok(entry);
    }
    case 'PUT items/:id/set': {
      if (body.set && !body.set.cameras?.length) return fail(400, 'bad_input', 'cameras must have 1 to 12 entries, not 0.');
      const entry = one(db.items)!;
      draftOf(entry).set = body.set;
      return ok(entry);
    }
    case 'POST items/:id/set/:sub': return c === 'preview' ? ok(picture(`set_${body.camera}`, 'other')) : ok(job('jset', { shot_id: null, take_id: null, item_id: id, type: 'set_build', agent: 'set_builder', title: 'Build set', status: 'ready' }), 201);
    case 'POST shots/:id/staging/:sub': return ok(picture('staged', 'other'));
    case 'POST items/:id/approve': {
      const entry = one(db.items)!;
      if (!entry.latest.description) return fail(409, 'no_description', 'Add a description before approving this item.');
      entry.latest.status = 'approved';
      entry.approved = entry.latest;
      return ok(entry);
    }
    case 'DELETE projects/:id': {
      const project = one(db.projects)!;
      if (searchParams.get('confirm') !== project.slug) return fail(400, 'bad_input', `Add ?confirm=${project.slug} to delete this project.`);
      db.projects = db.projects.filter((p) => p !== project);
      return { status: 204 };
    }
    case 'DELETE items/:id':
      if (one(db.items)!.used_by_shots) return fail(409, 'conflict', `${one(db.items)!.name} is pinned in The letter. Remove it there first.`);
      db.items = db.items.filter((i) => i.id !== id);
      return { status: 204 };
    case 'DELETE scenes/:id': db.scenes = db.scenes.filter((s) => s.id !== id); return { status: 204 };
    case 'DELETE shots/:id': db.shots = db.shots.filter((s) => s.id !== id); return { status: 204 };
    case 'DELETE takes/:id': db.takes = db.takes.filter((t) => t.id !== id); return { status: 204 };
    case 'GET episodes/:id/exports': return ok(db.exports.filter((x) => x.episode_id === id));
    case 'POST episodes/:id/exports': {
      if (!body.include_unapproved) return fail(409, 'conflict', 'Approve a take of every shot first, or include unapproved shots. Not approved: "The letter" (scene 1, shot 1).');
      const made = exported(db.exports.length + 1, { status: 'working', media: null });
      db.exports.unshift(made);
      db.jobs.unshift(job(made.job_id, { type: 'export', agent: null, shot_id: null, take_id: null, title: 'Export episode 1: The letter', status: 'running', progress: 0.37, model_name: '', finished_at: null }));
      return ok(made, 201);
    }
    case 'GET episodes/:id/music': return ok(db.music.filter((m) => m.episode_id === id));
    case 'POST episodes/:id/music': {
      const made = song(db.music.length + 1, { status: 'working', media: null, caption: '', brief: body.brief });
      db.music.unshift(made);
      const base = { shot_id: null, take_id: null, model_name: '', finished_at: null };
      db.jobs.unshift(job(made.job_id, { ...base, type: 'music', agent: 'composer', title: 'Make music', status: 'waiting', depends_on: ['jplan'], progress: 0, started_at: null }), job('jplan', { ...base, type: 'score', agent: 'chat', title: 'Plan music', status: 'running', progress: 0.2 }));
      return ok(made, 201);
    }
    case 'POST music/:id/choose': for (const m of db.music) m.chosen = m.id === id; return ok(one(db.music));
    case 'DELETE music/:id': db.music = db.music.filter((m) => m.id !== id); return { status: 204 };
    case 'GET episodes/:id/scenes': return ok(db.scenes.filter((s) => s.episode_id === id));
    case 'GET scenes/:id/shots': return ok(db.shots.filter((s) => s.scene_id === id));
    case 'GET shots/:id': return one(db.shots) ? ok(one(db.shots)) : fail(404, 'not_found', 'There is no shot with this id.');
    case 'PATCH shots/:id': return ok(Object.assign(one(db.shots)!, body.spec ? { spec: body.spec } : {}));
    case 'POST shots/:id/run': return one(db.shots)!.status === 'working' ? fail(409, 'working', 'Shot is already working.') : ok([db.jobs[0]], 201);
    case 'GET shots/:id/takes': return ok(db.takes.filter((t) => t.shot_id === id));
    case 'POST takes/:id/reject': return ok([db.jobs[0]], 201);
    case 'GET jobs': {
      const match = (key: 'project_id' | 'shot_id' | 'item_id' | 'status') => (j: Job) => !searchParams.get(key) || j[key] === searchParams.get(key);
      return ok(db.jobs.filter(match('project_id')).filter(match('shot_id')).filter(match('item_id')).filter(match('status')).slice(0, Number(searchParams.get('limit') ?? 100)));
    }
    case 'GET jobs/:id': return one(db.jobs) ? ok(one(db.jobs)) : fail(404, 'not_found', 'There is no job with this id.');
    case 'POST projects/:id/chat': {
      const field = (name: string) => String((body as FormData).get(name) ?? '');
      const base = { project_id: id, agent: field('agent') as Message['agent'], target: field('target') as Message['target'], target_id: field('target_id'), marked: null, marks: [], error: '', job_id: null, created_at: at(30) };
      const change = { op: 'edit_shot', label: 'Shot 1.1, The letter: framing', before: 'Medium close-up', after: 'Close-up at eye level', shot_id: 's1' };
      const added: Message[] = [{ ...base, id: `c${db.messages.length}`, author: 'you', text: field('text'), changes: [], state: 'done' }, { ...base, id: `c${db.messages.length + 1}`, author: 'agent', text: 'Moving closer shows her face.', changes: [change], state: 'proposed' }];
      db.messages.push(...added);
      return ok(added, 201);
    }
    case 'POST messages/:id/apply': return ok(Object.assign(one(db.messages)!, { state: 'applied' }));
    case 'GET queue': {
      const counts = { waiting: 0, ready: 0, running: 0, paused: 0, succeeded: 0, failed: 0, cancelled: 0 };
      for (const j of db.jobs) counts[j.status]++;
      return ok({ paused: db.paused, counts, pools: db.pools });
    }
    case 'POST queue/:id': db.paused = id === 'pause'; return handle(db, 'GET', '/api/queue', undefined);
    case 'GET moves': return ok([{ name: 'Push in', group: 'Closer or wider', use: 'A thought lands', framing: 'Medium shot at eye level', camera: "The camera pushes in toward the person's face", seconds: 3 }]);
    case 'GET backup': return ok(db.backup);
    case 'POST backup': db.backup.running = true; return ok(db.backup, 202);
    case 'POST items/:id/generate': return ok(db.jobs[0], 201);
    case 'POST items/:id/sheet': return ok([db.jobs[0]], 201);
    case 'GET episodes/:id/finish': return ok(db.finish);
    case 'POST episodes/:id/finish': return ok(db.finish.finish, 201);
    case 'GET episodes/:id/posting': return ok(db.posting);
    case 'POST episodes/:id/posting': return ok(db.jobs[0], 201);
    case 'POST episodes/:id/plan': return ok(db.jobs[0], 201);
    case 'PATCH pools/:id': return ok(Object.assign(one(db.pools)!, body));
    case 'GET pools': return ok(db.pools);
    case 'GET models': return ok(db.models);
    case 'POST models/:id/test': return ok({ ok: true, detail: 'The model answered.', ms: 820 });
    case 'GET agents': return ok(db.agents);
    case 'PATCH agents/:id': return ok(Object.assign(db.agents.find((agent) => agent.role === id)!, body));
    default: return fail(404, 'not_found', `The mock has no ${method} ${pathname}.`);
  }
}

export interface Call { method: string; path: string; body: any }

export function installMockApi(db = createMockDb()) {
  const calls: Call[] = [];
  globalThis.fetch = async (input, init = {}) => {
    const method = init.method ?? 'GET';
    const body = typeof init.body === 'string' ? JSON.parse(init.body) : init.body;
    calls.push({ method, path: String(input), body });
    const answer = handle(db, method, String(input), body);
    return new Response(answer.body === undefined ? null : JSON.stringify(answer.body), { status: answer.status });
  };
  return { db, calls, sent: (method: string) => calls.filter((call) => call.method === method) };
}
