import { useQuery } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { Link } from 'react-router';
import { api } from '../api/client';
import type { RunOptions } from '../api/client';
import { useAction, useProject } from '../api/hooks';
import { keys } from '../api/keys';
import type { ID, LibraryItem, SetCamera, SetCode, Shot, StagedActor, Staging } from '../api/types';
import { Alert, Button, EmptyState, IconButton, Input, Select, Switch, Textarea } from '../azrty';
import { ErrorNote, Media, Section, useDraft } from '../ui/common';
import { FormDialog } from '../ui/overlay';
import { NOW, ScheduleFields, toRunOptions } from '../ui/schedule';
import { isActive, JobChain } from './jobs';
import { SetPlan } from './SetPlan';

/** JSON with each point and size on one line. */
const pretty = (set: SetCode | null) => (set ? JSON.stringify(set, null, 2).replace(/\[\s+([-\d.,\s]+?)\s+\]/g, (_, numbers: string) => `[${numbers.replace(/\s+/g, ' ')}]`) : '');

function CameraStill({ itemId, versionId, camera }: { itemId: ID; versionId: ID; camera: string }) {
  // A set never changes under the same key: the key has its camera, and saving a set asks for new pictures.
  const still = useQuery({ queryKey: keys.setPreview(versionId, camera), queryFn: () => api.previewSet(itemId, versionId, camera), staleTime: Infinity, retry: false });
  return (
    <li className="az-card st-role">
      <Media file={still.data} alt={`The set through the camera ${camera}`} icon="camera" empty={still.isError ? still.error.message : 'Rendering, this takes some seconds'} />
      <div className="st-role__head"><h3 className="az-field__label">{camera}</h3></div>
    </li>
  );
}

function BuildDialog({ item, onClose }: { item: LibraryItem; onClose: () => void }) {
  const [note, setNote] = useState('');
  const [schedule, setSchedule] = useState(NOW);
  const build = useAction((options: RunOptions) => api.buildSet(item.id, { ...(note.trim() ? { note: note.trim() } : {}), ...options }), { stale: [['jobs'], keys.queue], done: 'Set queued', shown: true });
  const again = item.latest.set !== null;
  return (
    <FormDialog
      title={again ? 'Rebuild set' : 'Build set'} submitLabel={schedule.later ? 'Schedule' : again ? 'Rebuild set' : 'Build set'} submitIcon="sparkles"
      description={`The set builder reads the description and up to four pictures of ${item.name}. ${item.latest.status === 'approved' ? 'The result goes into a new draft.' : again ? 'The result replaces the set of this draft.' : ''}`.trim()}
      onSubmit={() => build.mutateAsync(toRunOptions(schedule))} onClose={onClose}
    >
      <Textarea
        label={again ? 'What to change' : 'Extra instructions'} rows={3} value={note} onChange={(e) => setNote(e.target.value)}
        hint={again ? 'With a change, everything else stays. Leave it empty to start over.' : 'Optional. For example the size of the room'}
      />
      <ScheduleFields value={schedule} onChange={setSchedule} />
    </FormDialog>
  );
}

function CodeEditor({ item, onDirty }: { item: LibraryItem; onDirty: (dirty: boolean) => void }) {
  const draft = useDraft({ code: pretty(item.latest.set) });
  const { code } = draft.value;
  const { dirty } = draft;
  useEffect(() => onDirty(dirty), [dirty, onDirty]);
  let set: SetCode | null = null;
  let problem = '';
  if (code.trim()) try { set = JSON.parse(code) as SetCode; } catch (error) { problem = `This is not valid JSON. ${(error as Error).message}`; }
  const save = useAction(() => api.saveSet(item.id, set), { stale: [keys.item(item.id), keys.items(item.project_id), ['set-preview']], done: set ? 'Set saved' : 'Set removed', shown: true });
  return (
    <details className="st-details" open={dirty || undefined}>
      <summary>Set code</summary>
      <form className="st-form" onSubmit={(e) => { e.preventDefault(); save.mutate(undefined, { onSuccess: draft.reset }); }}>
        <Textarea
          label="JSON" mono rows={20} spellCheck={false} value={code} onChange={(e) => { save.reset(); draft.set({ code: e.target.value }); }} {...(problem ? { error: problem } : {})}
          hint="Metres. x goes from the left wall to the right, y from the front wall to the back, z up. Empty removes the set."
        />
        {save.isError && <ErrorNote error={save.error} title="The set was not saved" />}
        <div className="st-actions">
          <Button type="submit" icon="save" disabled={!dirty || problem !== '' || save.isPending}>{save.isPending ? 'Checking' : 'Check and save'}</Button>
          {dirty && <Button type="button" variant="ghost" onClick={() => { save.reset(); draft.reset(); }}>Discard</Button>}
          {dirty && <span className="muted">Not saved yet</span>}
        </div>
      </form>
    </details>
  );
}

/** The 3D set of a place: the same room for every shot that plays there. */
export function SetSection({ item, onDirty }: { item: LibraryItem; onDirty: (dirty: boolean) => void }) {
  const [building, setBuilding] = useState(false);
  const project = useProject(item.project_id);
  const filter = { item_id: item.id, limit: 200 };
  const jobs = useQuery({ queryKey: keys.jobs(filter), queryFn: () => api.jobs(filter) });
  const builds = (jobs.data ?? []).filter((job) => job.type === 'set_build');
  const shown = builds.filter((job, index) => isActive(job) || (index === 0 && job.status === 'failed'));
  const { set } = item.latest;
  const missing = !item.latest.description.trim();
  const build = <Button variant="secondary" icon="sparkles" disabled={missing || shown.some(isActive)} onClick={() => setBuilding(true)}>{set ? 'Rebuild set' : 'Build set'}</Button>;
  return (
    <Section title="Set" meta={<span>Version {item.latest.number}</span>} actions={set && build}>
      {shown.length > 0 && <JobChain jobs={shown} />}
      {set ? (
        <>
          <ul className="st-grid st-grid--roles">{set.cameras.map((c) => <CameraStill key={c.name} itemId={item.id} versionId={item.latest.id} camera={c.name!} />)}</ul>
          <div className="az-card st-card"><SetPlan set={set} aspect={project.data?.aspect ?? '16:9'} label={`Plan of ${item.name} from above`} /></div>
        </>
      ) : (
        <EmptyState
          icon="box" title="No set yet" action={build}
          description={missing ? 'Describe this place and save it first.' : 'A set is a simple 3D copy of this place. Every shot that uses it gets the same room, furniture and camera positions.'}
        />
      )}
      <CodeEditor item={item} onDirty={onDirty} />
      {building && <BuildDialog item={item} onClose={() => setBuilding(false)} />}
    </Section>
  );
}

// --- Staging a shot in the set

const OWN = ' own'; // a camera name never starts with a space
const triple = (p: readonly number[]) => p.join(', ');

/** Position, target and lens as they are typed. */
interface Typed { at: string; look_at: string; lens: string }

function readPoint(text: string, what: string): [number, number, number] {
  const p = text.split(/[,\s]+/).filter(Boolean).map(Number);
  if (p.length !== 3 || p.some((n) => !Number.isFinite(n))) throw new Error(`${what} needs three numbers, such as 1.5, 0.4, 1.5.`);
  return p as [number, number, number];
}

/** Shows nothing when no pinned place has a set. */
export function StagingSection({ projectId, shot, onDirty }: { projectId: ID; shot: Shot; onDirty: (dirty: boolean) => void }) {
  const places = shot.refs.filter((ref) => ref.kind === 'place');
  const versions = useQuery({
    queryKey: ['items', 'pinned-sets', ...places.map((ref) => ref.version_id)], enabled: places.length > 0, staleTime: Infinity, // approved versions never change
    queryFn: async () => (await Promise.all(places.map(async (ref) => (await api.itemVersions(ref.item_id)).find((v) => v.id === ref.version_id)!))),
  });
  const version = versions.data?.find((v) => v?.set);
  if (!version?.set) return null;
  const place = places.find((ref) => ref.version_id === version.id)!;
  return <StagingEditor key={version.id} projectId={projectId} shot={shot} set={version.set} place={place.item_name} placeId={place.item_id} onDirty={onDirty} />;
}

function StagingEditor({ projectId, shot, set, place, placeId, onDirty }: { projectId: ID; shot: Shot; set: SetCode; place: string; placeId: ID; onDirty: (dirty: boolean) => void }) {
  const project = useProject(projectId);
  const draft = useDraft<{ staging: Staging | null }>({ staging: shot.spec.staging ?? null });
  const { dirty } = draft;
  const g = draft.value.staging;
  const [typed, setTyped] = useState<Typed | null>(null);
  const [problem, setProblem] = useState('');
  const save = useAction((staging: Staging | null) => api.updateShot(shot.id, { spec: { ...shot.spec, staging } }), { stale: [keys.shot(shot.id), keys.shots(shot.scene_id)], done: 'Staging saved', shown: true });
  const preview = useAction((staging: Staging) => api.previewStaging(shot.id, staging), { stale: [], shown: true });
  const unsaved = dirty || typed !== null;
  useEffect(() => onDirty(unsaved), [unsaved, onDirty]);

  const change = (staging: Staging | null) => { preview.reset(); save.reset(); setProblem(''); draft.set({ staging }); };
  const cast = shot.refs.filter((ref) => ref.kind === 'character');
  const marks = set.marks.map((m) => ({ value: m.name, label: m.name }));
  const free = cast.filter((ref) => !g?.actors.some((a) => a.item_id === ref.item_id));
  const chosen = g?.custom_camera && !g.camera ? g.custom_camera : set.cameras.find((c) => c.name === g?.camera);
  const own: Typed | null = g && !g.camera && g.custom_camera ? typed ?? { at: triple(g.custom_camera.at), look_at: triple(g.custom_camera.look_at), lens: String(g.custom_camera.lens) } : null;
  const setActor = (index: number, patch: Partial<StagedActor>) => change({ ...g!, actors: g!.actors.map((a, i) => (i === index ? { ...a, ...patch } : a)) });

  /** The staging with the typed camera, or null after showing what is wrong. */
  function read(): Staging | null {
    if (!own || !typed) return g;
    try {
      const lens = Number(own.lens);
      if (!(lens >= 12 && lens <= 200)) throw new Error('The lens is 12 to 200 mm.');
      const custom_camera: SetCamera = { at: readPoint(own.at, 'Position'), look_at: readPoint(own.look_at, 'Looks at'), lens };
      setProblem('');
      return { ...g!, custom_camera };
    } catch (error) {
      setProblem((error as Error).message);
      return null;
    }
  }
  function submit() {
    const next = g && read();
    if (g && !next) return;
    save.mutate(next, { onSuccess: () => { draft.reset(); setTyped(null); } });
  }
  function pickCamera(name: string) {
    setTyped(null);
    if (name !== OWN) return change({ ...g!, camera: name, custom_camera: null });
    const from = chosen ?? set.cameras[0]!;
    change({ ...g!, camera: '', custom_camera: { at: from.at, look_at: from.look_at, lens: from.lens } });
  }

  return (
    <Section title="Staging" meta={<span>In the set of <Link to={`/projects/${projectId}/library/${placeId}`}>{place}</Link></span>}>
      <form className="az-card st-card st-form" onSubmit={(e) => { e.preventDefault(); submit(); }}>
        {!g && (
          <div className="st-stack">
            <span className="muted">Choose a camera and where people stand. Takes then follow the room layout of the set.</span>
            <div><Button type="button" variant="secondary" icon="box" onClick={() => change({ camera: set.cameras[0]!.name!, actors: [], motion: false })}>Stage this shot</Button></div>
          </div>
        )}
        {g && (
          <>
            <SetPlan set={set} camera={chosen} aspect={project.data?.aspect ?? '16:9'} label={`Plan of ${place} from above`} />
            <Select label="Set camera" value={g.camera || OWN} options={[...set.cameras.map((c) => ({ value: c.name!, label: c.move ? `${c.name} (moves)` : c.name! })), { value: OWN, label: 'Own camera' }]} onChange={(e) => pickCamera(e.target.value)} />
            {own && (
              <div className="st-pair">
                <Input label="Position" hint="x, y, z in metres" value={own.at} onChange={(e) => { preview.reset(); setTyped({ ...own, at: e.target.value }); }} />
                <Input label="Looks at" hint="x, y, z in metres" value={own.look_at} onChange={(e) => { preview.reset(); setTyped({ ...own, look_at: e.target.value }); }} />
                <Input label="Lens in mm" type="number" min={12} max={200} value={own.lens} onChange={(e) => { preview.reset(); setTyped({ ...own, lens: e.target.value }); }} />
              </div>
            )}
            <fieldset className="st-rules">
              <legend className="az-field__label">People</legend>
              {g.actors.length === 0 && <span className="muted">Nobody is placed. The still shows the empty room.</span>}
              {g.actors.map((actor, index) => {
                const name = cast.find((ref) => ref.item_id === actor.item_id)?.item_name ?? 'Not pinned any more';
                return (
                  <div key={actor.item_id} className="st-stage">
                    <div className="st-inline st-inline--spread">
                      <span className="st-card__title">{name}</span>
                      <IconButton type="button" icon="trash-2" label={`Remove ${name}`} onClick={() => change({ ...g, actors: g.actors.filter((_, i) => i !== index) })} />
                    </div>
                    <div className="st-pair">
                      <Select label="Mark" aria-label={`Mark of ${name}`} options={marks} value={actor.mark} onChange={(e) => setActor(index, { mark: e.target.value })} />
                      <Select
                        label="Faces" aria-label={`${name} faces`} value={actor.facing} onChange={(e) => setActor(index, { facing: e.target.value })}
                        options={[
                          { value: '', label: 'As the mark says' }, { value: 'camera', label: 'The camera' },
                          ...g.actors.filter((a) => a !== actor).map((a) => ({ value: a.item_id, label: cast.find((ref) => ref.item_id === a.item_id)?.item_name ?? 'Unknown' })),
                          ...[...set.openings, ...set.objects].map((x) => ({ value: x.name, label: x.name })),
                        ]}
                      />
                      <Input label="Height in metres" aria-label={`Height of ${name}`} type="number" min={0.5} max={2.5} step={0.01} value={actor.height ?? 1.7} onChange={(e) => setActor(index, { height: Number(e.target.value) })} />
                    </div>
                    {g.motion && (
                      <div className="st-pair">
                        {[...(actor.path ?? []), ''].map((stop, at) => (
                          <Select
                            key={at} label={at === 0 ? 'Walks to' : 'Then to'} aria-label={`${name} walks to, stop ${at + 1}`} value={stop} options={[{ value: '', label: at === 0 ? 'Stays there' : 'Stops there' }, ...marks]}
                            onChange={(e) => setActor(index, { path: e.target.value ? [...(actor.path ?? []).slice(0, at), e.target.value, ...(actor.path ?? []).slice(at + 1)] : (actor.path ?? []).slice(0, at) })}
                          />
                        ))}
                      </div>
                    )}
                  </div>
                );
              })}
              {cast.length === 0 && <span className="muted">Pin a character to place them here.</span>}
              <div className="st-inline">{free.map((ref) => <Button key={ref.item_id} type="button" size="sm" variant="secondary" icon="plus" onClick={() => change({ ...g, actors: [...g.actors, { item_id: ref.item_id, mark: set.marks[Math.min(g.actors.length, set.marks.length - 1)]!.name, facing: '' }] })}>Place {ref.item_name}</Button>)}</div>
            </fieldset>
            <Switch label="Guide with a moving clip" hint="Still being tried out. For a moving camera or people who walk. Otherwise a still guides the take." checked={g.motion} onChange={(e) => change({ ...g, motion: e.target.checked, actors: e.target.checked ? g.actors : g.actors.map(({ path: _, ...actor }) => actor) })} />
            {preview.data && <Media file={preview.data} alt="Preview of the staging" />}
            {preview.isError && <ErrorNote error={preview.error} title="The preview could not be made" />}
          </>
        )}
        {problem && <Alert tone="bad">{problem}</Alert>}
        {save.isError && <ErrorNote error={save.error} title="The staging was not saved" />}
        {(g || unsaved) && (
          <div className="st-actions">
            <Button type="submit" icon="save" disabled={!unsaved || save.isPending || shot.status === 'working'}>Save staging</Button>
            {g && <Button type="button" variant="secondary" icon="eye" disabled={preview.isPending} onClick={() => { const next = read(); if (next) preview.mutate(next); }}>{preview.isPending ? 'Rendering' : 'Preview'}</Button>}
            {g && <Button type="button" variant="ghost" onClick={() => { setTyped(null); change(null); }}>Remove staging</Button>}
            {unsaved && <Button type="button" variant="ghost" onClick={() => { setTyped(null); setProblem(''); preview.reset(); draft.reset(); }}>Discard</Button>}
            {unsaved && <span className="muted">Not saved yet</span>}
          </div>
        )}
      </form>
    </Section>
  );
}
