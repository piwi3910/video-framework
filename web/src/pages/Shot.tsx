import { useQueries, useQuery } from '@tanstack/react-query';
import { Fragment, useEffect, useState } from 'react';
import { Link, useParams } from 'react-router';
import { api } from '../api/client';
import type { ShotInput } from '../api/client';
import { useAction, useEpisodes, useItems, useProject } from '../api/hooks';
import { keys } from '../api/keys';
import type { CheckOutput, Cut, DialogueLine, Finding, ID, LibraryItem, Move, Shot, Take } from '../api/types';
import { Alert, Badge, Button, Checkbox, CodeBlock, EmptyState, IconButton, Input, Select, Textarea } from '../azrty';
import { ErrorNote, Load, Media, Page, Section, StatusBadge, UnsavedGuard, useDraft } from '../ui/common';
import { ago, plural } from '../ui/format';
import { FINDINGS, KINDS, QUALITY, SHOT_STATUS, TAKE_STATUS } from '../ui/labels';
import { MarkButton } from '../ui/chat';
import { DeleteMenu } from '../ui/delete';
import { FormDialog } from '../ui/overlay';
import { RunShotDialog } from './Episode';
import { JobChain } from './jobs';
import { StagingSection } from './SetSection';

const staleAfterShotChange = (shot: Shot) => [keys.shot(shot.id), keys.shots(shot.scene_id)];

function useShotPlace(projectId: ID, shot: Shot | undefined) {
  const episodes = useEpisodes(projectId);
  const scenes = useQueries({ queries: (shot ? [shot.episode_id] : []).map((id) => ({ queryKey: keys.scenes(id), queryFn: () => api.scenes(id) })) });
  return { scene: scenes[0]?.data?.find((s) => s.id === shot?.scene_id), episode: episodes.data?.find((e) => e.id === shot?.episode_id) };
}

export function Findings({ findings, status }: { findings: Finding[]; status: Take['status'] }) {
  if (findings.length === 0) {
    const pending = status === 'generating' || status === 'reviewing';
    return <span className="muted">{pending ? 'The checks have not finished.' : status === 'error' ? 'Not checked, because the take failed.' : 'No problems found.'}</span>;
  }
  // Failures first: they are why a take did not pass.
  const sorted = [...findings].sort((a, b) => Number(b.severity === 'fail') - Number(a.severity === 'fail'));
  return (
    <ul className="st-findings">
      {sorted.map((finding, index) => (
        <li key={index}>
          <div className="st-inline">
            {finding.severity === 'fail' ? <Badge tone="bad" icon="x">Fail</Badge> : <Badge tone="warn" icon="triangle-alert">Warning</Badge>}
            {FINDINGS[finding.code] ? <span title={finding.code}>{FINDINGS[finding.code]}</span> : <span className="mono">{finding.code}</span>}
          </div>
          <span>{finding.detail}</span>
          <span className="muted">Found by <span className="mono">{finding.source}</span></span>
        </li>
      ))}
    </ul>
  );
}

const shotJobs = (shot: Shot) => {
  const filter = { shot_id: shot.id, limit: 200 };
  return { queryKey: keys.jobs(filter), queryFn: () => api.jobs(filter) };
};

/** The numbers behind the findings, from the take's check job. Shows nothing when the take was not measured. */
function Measurements({ shot, take }: { shot: Shot; take: Take }) {
  const jobs = useQuery(shotJobs(shot));
  const job = jobs.data?.find((j) => j.take_id === take.id && j.type === 'check' && j.status === 'succeeded');
  const m = (job?.output as CheckOutput | null | undefined)?.measured;
  if (!m?.frames) return null;
  const rows: [string, string][] = [
    ...(m.people ?? []).map((p): [string, string] => [`Face of ${p.name}`, p.face_median === null ? 'Not measured' : `${p.face_median.toFixed(2)}, lowest ${(p.face_worst ?? 0).toFixed(2)}`]),
    ...(m.voices ?? []).map((v): [string, string] => [`Voice of ${v.name}${v.line ? `, line ${v.line}` : ''}`, v.score === null ? 'Too short to measure' : v.score.toFixed(2)]),
    ['Heard', m.heard || 'No speech'],
    ...(m.speech_ends != null && m.seconds != null ? [['Speech ends', `${m.speech_ends.toFixed(1)} s of ${m.seconds.toFixed(1)} s`] as [string, string]] : []),
    ['Most faces at once', String(m.faces_most ?? 0)],
    ['Longest freeze', plural(m.longest_freeze ?? 0, 'frame')],
    ['Cuts', String(m.hard_cuts ?? 0)],
  ];
  return (
    <details className="st-details">
      <summary>Measurements</summary>
      <dl className="az-props st-props">{rows.map(([label, value]) => <Fragment key={label}><dt>{label}</dt><dd>{value}</dd></Fragment>)}</dl>
      <span className="muted">1 is an identical face or voice. A face needs {FACE_LIMIT}, a voice {VOICE_LIMIT}.</span>
    </details>
  );
}
// The limits of the checks service, in checks/measure.py.
const FACE_LIMIT = 0.36;
const VOICE_LIMIT = 0.35;

function RejectDialog({ take, shot, onClose }: { take: Take; shot: Shot; onClose: () => void }) {
  const [reason, setReason] = useState('');
  const reject = useAction(() => api.rejectTake(take.id, reason.trim()), {
    stale: [...staleAfterShotChange(shot), ['jobs'], keys.queue], done: `Take ${take.number} rejected. A new take is queued.`, shown: true,
  });
  return (
    <FormDialog
      title={`Reject take ${take.number}`} description="Say what is wrong. The next take changes one thing to fix it." submitLabel="Reject take" danger disabled={!reason.trim()}
      onSubmit={() => reject.mutateAsync(undefined)} onClose={onClose}
    >
      <Textarea label="Reason" required rows={3} placeholder="Her coat is blue, it should be red" value={reason} onChange={(e) => setReason(e.target.value)} />
    </FormDialog>
  );
}

function TakeCard({ shot, take }: { shot: Shot; take: Take }) {
  const [dialog, setDialog] = useState<'approve' | 'reject' | null>(null);
  const approve = useAction(() => api.approveTake(take.id), { stale: staleAfterShotChange(shot), done: `Take ${take.number} approved`, shown: true });
  const sound = useAction(() => api.soundTake(take.id), { stale: [...staleAfterShotChange(shot), ['jobs'], keys.queue], done: `Take ${take.number} gets a new sound. The picture stays as it is.`, shown: true });
  const finished = take.media !== null && (take.status === 'passed' || take.status === 'rejected');
  const canSound = take.quality === 'final' && take.media?.mime.startsWith('video/') === true;
  const working = shot.status === 'working'; // the server refuses decisions until the new take is done
  const fails = take.findings.filter((finding) => finding.severity === 'fail').length;
  const warnings = [
    fails > 0 ? `This take has ${plural(fails, 'failed check')}.` : '',
    shot.approved_take_id && shot.approved_take_id !== take.id ? 'It replaces the take that is approved now.' : '',
  ].filter(Boolean).join(' ');
  return (
    <li className="az-card st-take" aria-label={`Take ${take.number}`}>
      <Media file={take.media} alt={`Take ${take.number}`} controls icon="film" empty={take.status === 'error' ? 'No result' : 'Not ready yet'} />
      <div className="st-take__body">
        <div className="st-inline st-inline--spread"><h3 className="st-card__title">Take {take.number}</h3>
          <div className="st-inline">
            <StatusBadge info={QUALITY[take.quality]} />
            <StatusBadge info={TAKE_STATUS[take.status]} />
            <DeleteMenu
              of={`take ${take.number}`} action="Delete take" description={`Deletes take ${take.number}. Its video moves to the trash folder on the server. The approved take can't be deleted.`}
              run={() => api.deleteTake(take.id)} stale={staleAfterShotChange(shot)} done={`Take ${take.number} deleted`}
            />
          </div>
        </div>
        <div className="st-meta"><span>{ago(take.created_at)}</span><span>Seed <span className="mono">{take.seed}</span></span></div>
        <div className="st-stack"><h4 className="az-field__label">Changed from the previous take</h4><span>{take.change || (take.number === 1 ? 'Nothing, this is the first take.' : 'Not recorded')}</span></div>
        <div className="st-stack"><h4 className="az-field__label">Findings</h4><Findings findings={take.findings} status={take.status} /></div>
        <Measurements shot={shot} take={take} />
        <details className="st-details"><summary>Prompt</summary>{take.prompt ? <CodeBlock title="prompt" code={take.prompt} copyable maxHeight={260} /> : <span className="muted">Not written yet.</span>}</details>
        {finished && (
          <div className="st-actions st-tile__foot">
            <MarkButton file={take.media!} label={`take ${take.number}`} />
            {take.quality === 'final' && <Button size="sm" icon="check" disabled={working} onClick={() => setDialog('approve')}>Approve take</Button>}
            {canSound && <Button size="sm" variant="secondary" icon="music" disabled={sound.isPending} onClick={() => sound.mutate(undefined)}>New sound</Button>}
            <Button size="sm" variant="secondary" icon="x" disabled={working} onClick={() => setDialog('reject')}>Reject take</Button>
            {working && <span className="muted">Wait for the take in progress</span>}
          </div>
        )}
        {!finished && take.status === 'approved' && canSound && (
          <div className="st-actions st-tile__foot">
            <Button size="sm" variant="secondary" icon="music" disabled={sound.isPending} onClick={() => sound.mutate(undefined)}>New sound</Button>
          </div>
        )}
      </div>
      {dialog === 'approve' && <FormDialog title={`Approve take ${take.number}`} description={`${warnings} It becomes the final version of this shot.`.trim()} submitLabel="Approve take" submitIcon="check" onSubmit={() => approve.mutateAsync(undefined)} onClose={() => setDialog(null)} />}
      {dialog === 'reject' && <RejectDialog take={take} shot={shot} onClose={() => setDialog(null)} />}
    </li>
  );
}

/** Fills in the wording of a camera move that is known to work. What the user wrote about the framing stays. */
function MovePicker({ label, onPick }: { label: string; onPick: (move: Move) => void }) {
  const moves = useQuery({ queryKey: keys.moves, queryFn: api.moves, staleTime: Infinity });
  if (!moves.data?.length) return null;
  return (
    <Select
      label={label} hint="Wording that works on this video model" value=""
      options={[{ value: '', label: 'Choose a move' }, ...moves.data.map((move) => ({ value: move.name, label: `${move.group}: ${move.name} (${move.use.toLowerCase()})` }))]}
      onChange={(e) => { const move = moves.data.find((m) => m.name === e.target.value); if (move) onPick(move); }}
    />
  );
}

function SpecEditor({ projectId, shot, onDirty }: { projectId: ID; shot: Shot; onDirty: (dirty: boolean) => void }) {
  const items = useItems(projectId);
  const draft = useDraft({ title: shot.title, ...shot.spec, dialogue: shot.spec.dialogue ?? [], cuts: shot.spec.cuts ?? [], duration_s: String(shot.spec.duration_s) });
  const { value, dirty } = draft;
  useEffect(() => onDirty(dirty), [dirty, onDirty]);
  const [problem, setProblem] = useState('');
  const save = useAction((body: ShotInput) => api.updateShot(shot.id, body), { stale: staleAfterShotChange(shot), done: 'Shot saved', shown: true });

  // Someone who speaks should be pinned, so that their voice and face are fixed.
  const speakers = new Map(shot.refs.filter((ref) => ref.kind === 'character').map((ref) => [ref.item_id, ref.item_name]));
  const speakerOptions = (current: ID) => [
    { value: '', label: speakers.size ? 'Choose a speaker' : 'Pin a character first' },
    ...[...speakers].map(([id, name]) => ({ value: id, label: name })),
    ...(current && !speakers.has(current) ? [{ value: current, label: `${items.data?.find((i) => i.id === current)?.name ?? 'Unknown item'} (not pinned)` }] : []),
  ];
  const setLine = (index: number, patch: Partial<DialogueLine>) => draft.set({ dialogue: value.dialogue.map((line, i) => (i === index ? { ...line, ...patch } : line)) });

  const setCut = (index: number, patch: Partial<Cut>) => draft.set({ cuts: value.cuts.map((cut, i) => (i === index ? { ...cut, ...patch } : cut)) });
  const cutting = value.cuts.length > 0;
  // One camera position becomes the first of two, so nothing that was written is lost.
  const addCut = () => draft.set({ cuts: [...(cutting ? value.cuts : [{ seconds: 3, framing: value.framing, camera: value.camera, action: value.action }]), { seconds: 3, framing: '', camera: '', action: '' }] });
  const dropCut = (index: number) => {
    const cuts = value.cuts.filter((_, i) => i !== index);
    const dialogue = value.dialogue.map((line) => ({ ...line, cut: Math.max(1, (line.cut ?? 1) > index ? (line.cut ?? 1) - 1 : line.cut ?? 1) }));
    draft.set(cuts.length > 1 ? { cuts, dialogue } : { cuts: [], dialogue: dialogue.map(({ cut: _, ...line }) => line), action: cuts[0]!.action, framing: cuts[0]!.framing, camera: cuts[0]!.camera });
  };

  function submit() {
    const { title, ...spec } = value;
    const duration_s = Number(spec.duration_s);
    if (!(duration_s > 0)) return setProblem('Duration must be more than 0 s.');
    if (spec.dialogue.some((line) => !line.speaker_item_id)) return setProblem('Choose a speaker for every line, or remove the line.');
    setProblem('');
    save.mutate({ ...(draft.changes.title !== undefined ? { title } : {}), spec: { ...spec, duration_s } }, { onSuccess: draft.reset });
  }

  return (
    <Section title="Shot description">
      <form className="az-card st-card st-form" onSubmit={(e) => { e.preventDefault(); submit(); }}>
        <Input label="Title" required value={value.title} onChange={(e) => draft.set({ title: e.target.value })} />
        <Textarea label={cutting ? 'Summary' : 'Action'} rows={cutting ? 2 : 3} hint={cutting ? 'The whole shot in one sentence' : 'What happens, in one or two sentences'} value={value.action} onChange={(e) => draft.set({ action: e.target.value })} />
        <div className="st-pair">
          {!cutting && <Input label="Framing" placeholder="Medium close-up" value={value.framing} onChange={(e) => draft.set({ framing: e.target.value })} />}
          {!cutting && <Input label="Camera" placeholder="Slow push in" value={value.camera} onChange={(e) => draft.set({ camera: e.target.value })} />}
          {!cutting && <MovePicker label="Camera move or effect" onPick={(move) => draft.set({ camera: move.camera, framing: value.framing || move.framing, action: value.action || move.action || '', ...(Number(value.duration_s) < move.seconds ? { duration_s: String(move.seconds) } : {}) })} />}
          <Input label="Sound" placeholder="Rain on glass" value={value.sound} onChange={(e) => draft.set({ sound: e.target.value })} />
          {!cutting && <Input label="Duration in seconds" type="number" min={0.1} step="any" value={value.duration_s} onChange={(e) => draft.set({ duration_s: e.target.value })} />}
        </div>
        <fieldset className="st-rules">
          <legend className="az-field__label">Cuts</legend>
          <span className="muted">{cutting ? 'Made in one clip, so people, light and room stay the same. A cut lasts longer when its lines need it.' : 'One camera position for the whole shot.'}</span>
          {value.cuts.map((cut, index) => (
            <div key={index} className="st-cut">
              <div className="st-inline st-inline--spread">
                <strong>Cut {index + 1}</strong>
                <IconButton icon="trash-2" label={`Remove cut ${index + 1}`} onClick={() => dropCut(index)} />
              </div>
              <Textarea aria-label={`Action of cut ${index + 1}`} rows={2} required placeholder="What happens" value={cut.action} onChange={(e) => setCut(index, { action: e.target.value })} />
              <div className="st-pair">
                <Input label={`Framing of cut ${index + 1}`} placeholder="Close-up at eye level" value={cut.framing} onChange={(e) => setCut(index, { framing: e.target.value })} />
                <Input label={`Camera of cut ${index + 1}`} placeholder="Holds still" value={cut.camera} onChange={(e) => setCut(index, { camera: e.target.value })} />
                <MovePicker label={`Move or effect of cut ${index + 1}`} onPick={(move) => setCut(index, { camera: move.camera, framing: cut.framing || move.framing, action: cut.action || move.action || '', seconds: Math.max(cut.seconds, move.seconds) })} />
                <Input label={`Seconds of cut ${index + 1}`} type="number" min={1.5} max={10} step={0.5} value={String(cut.seconds)} onChange={(e) => setCut(index, { seconds: Number(e.target.value) })} />
              </div>
            </div>
          ))}
          <div><Button size="sm" variant="secondary" icon="plus" disabled={value.cuts.length >= 6} onClick={addCut}>Add cut</Button></div>
        </fieldset>
        <fieldset className="st-rules">
          <legend className="az-field__label">Dialogue</legend>
          {value.dialogue.length === 0 && <span className="muted">Nobody speaks in this shot.</span>}
          {value.dialogue.map((line, index) => (
            <div key={index} className="st-line">
              <Select aria-label={`Speaker of line ${index + 1}`} options={speakerOptions(line.speaker_item_id)} value={line.speaker_item_id} onChange={(e) => setLine(index, { speaker_item_id: e.target.value })} />
              <Input aria-label={`Line ${index + 1}`} placeholder="What they say" value={line.line} onChange={(e) => setLine(index, { line: e.target.value })} />
              <Input aria-label={`Manner of line ${index + 1}`} placeholder="How, for example quietly" value={line.manner} onChange={(e) => setLine(index, { manner: e.target.value })} />
              {cutting && <Select aria-label={`Cut of line ${index + 1}`} options={value.cuts.map((_, i) => ({ value: String(i + 1), label: `Cut ${i + 1}` }))} value={String(line.cut ?? 1)} onChange={(e) => setLine(index, { cut: Number(e.target.value) })} />}
              <IconButton icon="trash-2" label={`Remove line ${index + 1}`} onClick={() => draft.set({ dialogue: value.dialogue.filter((_, i) => i !== index) })} />
            </div>
          ))}
          <div><Button size="sm" variant="secondary" icon="plus" onClick={() => draft.set({ dialogue: [...value.dialogue, { speaker_item_id: speakers.size === 1 ? [...speakers.keys()][0]! : '', line: '', manner: '' }] })}>Add line</Button></div>
        </fieldset>
        {problem && <Alert tone="bad">{problem}</Alert>}
        {save.isError && <ErrorNote error={save.error} title="The shot was not saved" />}
        <div className="st-actions">
          <Button type="submit" icon="save" disabled={!dirty || save.isPending}>Save</Button>
          {dirty && <Button variant="ghost" onClick={() => { draft.reset(); setProblem(''); }}>Discard</Button>}
          {dirty && <span className="muted">Not saved yet</span>}
        </div>
      </form>
    </Section>
  );
}

export function ItemPicker({ projectId, shot, onClose }: { projectId: ID; shot: Shot; onClose: () => void }) {
  const items = useItems(projectId);
  const [chosen, setChosen] = useState<ID[]>(shot.refs.map((ref) => ref.item_id));
  const [search, setSearch] = useState('');
  const save = useAction((item_ids: ID[]) => api.updateShot(shot.id, { item_ids }), { stale: [...staleAfterShotChange(shot), keys.items(projectId)], done: 'Pinned items saved', shown: true });
  const matches = (item: LibraryItem) => `${item.name} ${KINDS[item.kind].one}`.toLowerCase().includes(search.trim().toLowerCase());
  const toggle = (id: ID, on: boolean) => setChosen((ids) => (on ? [...ids, id] : ids.filter((other) => other !== id)));
  return (
    <FormDialog title="Choose items" description="The shot pins the approved version of each item, so it does not change when the library does." submitLabel="Pin items" submitIcon="pin" disabled={!items.data} onSubmit={() => save.mutateAsync(chosen)} onClose={onClose}>
      <Load query={items}>
        {(list) => {
          const approved = list.filter((item) => item.approved);
          const waiting = list.filter((item) => !item.approved && matches(item));
          const shown = approved.filter(matches);
          return (
            <>
              <Input label="Search" icon="search" value={search} onChange={(e) => setSearch(e.target.value)} />
              {approved.length === 0 && <Alert tone="warn" title="No approved items yet">Shots can only use approved versions. Open an item in the library and approve it first.</Alert>}
              {approved.length > 0 && shown.length === 0 && <span className="muted">No approved item matches this search.</span>}
              <ul className="st-picker">
                {shown.map((item) => (
                  <li key={item.id}>
                    <Checkbox checked={chosen.includes(item.id)} onChange={(e) => toggle(item.id, e.target.checked)} label={item.name} hint={`${KINDS[item.kind].one}, version ${item.approved!.number}`} />
                  </li>
                ))}
              </ul>
              {waiting.length > 0 && (
                <div className="st-stack">
                  <span className="az-field__label">Not available: no approved version</span>
                  <span className="muted">Approve a version in the library to use {waiting.length === 1 ? 'this item' : 'these items'}.</span>
                  <ul className="st-bullets">{waiting.map((item) => <li key={item.id}><Link to={`/projects/${projectId}/library/${item.id}`}>{item.name}</Link> <span className="muted">{KINDS[item.kind].one}</span></li>)}</ul>
                </div>
              )}
            </>
          );
        }}
      </Load>
    </FormDialog>
  );
}

function PinnedItems({ projectId, shot }: { projectId: ID; shot: Shot }) {
  const [picking, setPicking] = useState(false);
  const update = useAction(() => api.updateRefs(shot.id), { stale: staleAfterShotChange(shot), done: 'Items updated to their newest approved versions' });
  const outdated = shot.refs.filter((ref) => ref.outdated).length;
  return (
    <Section title="Pinned items" actions={<Button size="sm" variant="secondary" icon="pin" onClick={() => setPicking(true)}>Choose items</Button>}>
      {outdated > 0 && (
        <Alert tone="warn" title={`${plural(outdated, 'item')} outdated`} action={<Button size="sm" variant="secondary" disabled={update.isPending} onClick={() => update.mutate(undefined)}>Update items</Button>}>
          A newer version is approved in the library.
        </Alert>
      )}
      {shot.refs.length === 0 ? <EmptyState icon="pin" title="No items pinned" description="Pin the characters, clothes and places in this shot, so they look the same as elsewhere." /> : (
        <ul className="st-list az-card">
          {shot.refs.map((ref) => (
            <li key={ref.item_id} className="st-list__row">
              <div className="st-list__text">
                <Link to={`/projects/${projectId}/library/${ref.item_id}`}>{ref.item_name}</Link>
                <span className="muted">{KINDS[ref.kind].one}, version {ref.version_number}</span>
              </div>
              {ref.outdated && <Badge tone="warn" icon="history">Outdated</Badge>}
            </li>
          ))}
        </ul>
      )}
      {picking && <ItemPicker projectId={projectId} shot={shot} onClose={() => setPicking(false)} />}
    </Section>
  );
}

function ShotJobs({ shot }: { shot: Shot }) {
  const [all, setAll] = useState(false);
  const jobs = useQuery(shotJobs(shot));
  return (
    <Section title="Jobs">
      <Load query={jobs}>
        {(list) => {
          if (list.length === 0) return <EmptyState icon="list-checks" title="No jobs yet" description="Run the shot, and each step shows up here with its progress." />;
          const newest = list.find((job) => job.take_id)?.take_id ?? null;
          const current = newest ? list.filter((job) => job.take_id === newest || (!job.take_id && job.status !== 'succeeded' && job.status !== 'cancelled')) : list;
          const older = list.length - current.length;
          return (
            <>
              <JobChain jobs={all ? list : current} />
              {older > 0 && <div><Button size="sm" variant="ghost" onClick={() => setAll(!all)}>{all ? 'Show latest take' : `Show ${older} older`}</Button></div>}
            </>
          );
        }}
      </Load>
    </Section>
  );
}

function NextStep({ shot, takes }: { shot: Shot; takes: Take[] }) {
  if (shot.status !== 'needs_you') return null;
  const passed = takes.find((take) => take.status === 'passed');
  if (passed && passed.quality !== 'final') return <Alert tone="info" icon="eye" title={passed.quality === 'draft' ? 'The draft is ready' : 'The storyboard is ready'}>Mark what you don't like and tell an agent, or run the shot in final quality.</Alert>;
  if (passed) return <Alert tone="info" icon="eye" title={`Take ${passed.number} passed its checks`}>Look at it, then approve it or reject it with a reason.</Alert>;
  return <Alert tone="warn" title="This shot needs you">No take passed its checks. Approve one anyway, reject one with a reason, or change the description and run the shot again.</Alert>;
}

export default function ShotRoute() {
  const { shotId = '' } = useParams();
  return <ShotPage key={shotId} id={shotId} />;
}

function ShotPage({ id }: { id: ID }) {
  const { projectId = '' } = useParams();
  const project = useProject(projectId);
  const query = useQuery({ queryKey: keys.shot(id), queryFn: () => api.shot(id) });
  const takes = useQuery({ queryKey: keys.takes(id), queryFn: () => api.takes(id) });
  const { episode, scene } = useShotPlace(projectId, query.data);
  const [running, setRunning] = useState(false);
  const [specDirty, setSpecDirty] = useState(false);
  const [stagingDirty, setStagingDirty] = useState(false);
  const dirty = specDirty || stagingDirty;
  const shot = query.data;
  const title = shot ? shot.title || `Shot ${shot.number}` : 'Shot';
  return (
    <Page
      title={title}
      crumbs={[
        <Link to="/projects">Projects</Link>, <Link to={`/projects/${projectId}`}>{project.data?.name ?? 'Project'}</Link>,
        ...(episode ? [<Link to={`/projects/${projectId}/episodes/${episode.id}`}>{episode.number}. {episode.title}</Link>] : []),
        shot ? `Shot ${shot.number}` : 'Shot',
      ]}
      meta={shot && <><StatusBadge info={SHOT_STATUS[shot.status]} />{scene && <span>Scene {scene.number}: {scene.title}</span>}<span>Shot {shot.number}</span><span>{shot.spec.duration_s} s</span></>}
      actions={shot && (
        <>
          {dirty && <span className="muted">Save your changes before running</span>}
          <Button icon="play" disabled={dirty || shot.status === 'working'} onClick={() => setRunning(true)}>{shot.status === 'working' ? 'Working' : 'Run shot'}</Button>
          <DeleteMenu
            of="this shot" action="Delete shot" description="Deletes the shot with all its takes. The videos move to the trash folder on the server."
            run={() => api.deleteShot(shot.id)} stale={[keys.shots(shot.scene_id), keys.items(projectId)]} done={`Shot ${shot.number} deleted`} leaveTo={`/projects/${projectId}/episodes/${shot.episode_id}`}
          />
        </>
      )}
    >
      <Load query={query}>
        {(data) => (
          <>
            <NextStep shot={data} takes={takes.data ?? []} />
            <Section title="Takes" meta={takes.data && takes.data.length > 0 && <span>Newest first</span>}>
              <Load query={takes}>
                {(list) => list.length === 0
                  ? <EmptyState icon="film" title="No takes yet" description="Describe the shot, pin its items, then run it." />
                  : <ul className="st-takes">{list.map((take) => <TakeCard key={take.id} shot={data} take={take} />)}</ul>}
              </Load>
            </Section>
            <div className="st-columns">
              <div className="st-column">
                <SpecEditor projectId={projectId} shot={data} onDirty={setSpecDirty} />
                <StagingSection projectId={projectId} shot={data} onDirty={setStagingDirty} />
              </div>
              <div className="st-column">
                <PinnedItems projectId={projectId} shot={data} />
                <ShotJobs shot={data} />
              </div>
            </div>
            {running && <RunShotDialog shot={data} onClose={() => setRunning(false)} />}
          </>
        )}
      </Load>
      <UnsavedGuard dirty={dirty} />
    </Page>
  );
}
