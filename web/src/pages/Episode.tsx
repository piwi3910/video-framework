import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router';
import { api } from '../api/client';
import type { RunOptions } from '../api/client';
import { useAction, useEpisodes, useProject, useScenes } from '../api/hooks';
import { keys } from '../api/keys';
import type { ID, Scene, Shot } from '../api/types';
import { Alert, Badge, Button, EmptyState, Input, Textarea } from '../azrty';
import { Load, Media, Page, Section, StatusBadge } from '../ui/common';
import { plural } from '../ui/format';
import { KINDS, SHOT_STATUS, TAKE_STATUS } from '../ui/labels';
import { DeleteMenu } from '../ui/delete';
import { FormDialog } from '../ui/overlay';
import { NOW, RunDialog, ScheduleFields, toRunOptions } from '../ui/schedule';
import { ExportSection } from './Exports';
import { FinishSection } from './Finish';
import { MusicSection } from './Music';
import { PostingSection } from './Posting';
import { EpisodeDialog } from './Project';

function SceneDialog({ episodeId, scene, onClose }: { episodeId: ID; scene?: Scene; onClose: () => void }) {
  const [title, setTitle] = useState(scene?.title ?? '');
  const [description, setDescription] = useState(scene?.description ?? '');
  const save = useAction((body: { title: string; description: string }) => (scene ? api.updateScene(scene.id, body) : api.createScene(episodeId, body)), {
    stale: [keys.scenes(episodeId)], done: scene ? 'Scene saved' : 'Scene added', shown: true,
  });
  return (
    <FormDialog title={scene ? 'Edit scene' : 'New scene'} submitLabel={scene ? 'Save' : 'Add scene'} onSubmit={() => save.mutateAsync({ title, description })} onClose={onClose}>
      <Input label="Title" required value={title} onChange={(e) => setTitle(e.target.value)} />
      <Textarea label="Description" hint="Where and when it plays, and what happens" value={description} onChange={(e) => setDescription(e.target.value)} />
    </FormDialog>
  );
}

function WriteDialog({ scene, onClose }: { scene: Scene; onClose: () => void }) {
  const [brief, setBrief] = useState(scene.description);
  const [shots, setShots] = useState('');
  const [schedule, setSchedule] = useState(NOW);
  const write = useAction((options: RunOptions) => api.writeScene(scene.id, { brief: brief.trim(), ...(shots ? { shots: Number(shots) } : {}), ...options }), {
    stale: [['jobs'], keys.queue], done: 'Writer queued. Draft shots appear here when it finishes.', shown: true,
  });
  return (
    <FormDialog
      title="Write shots" description="The writer agent turns your brief into draft shots. Shots that exist stay as they are." submitLabel={schedule.later ? 'Schedule' : 'Write shots'} submitIcon="sparkles"
      onSubmit={() => write.mutateAsync(toRunOptions(schedule))} onClose={onClose}
    >
      <Textarea label="Brief" required rows={5} value={brief} onChange={(e) => setBrief(e.target.value)} />
      <Input label="Number of shots" type="number" min={1} step={1} placeholder="Writer decides" value={shots} onChange={(e) => setShots(e.target.value)} />
      <ScheduleFields value={schedule} onChange={setSchedule} />
    </FormDialog>
  );
}

function PlanDialog({ episodeId, onClose }: { episodeId: ID; onClose: () => void }) {
  const [idea, setIdea] = useState('');
  const [seconds, setSeconds] = useState('60');
  const plan = useAction(() => api.planEpisode(episodeId, { idea: idea.trim(), seconds: Number(seconds) }), {
    stale: [['jobs'], keys.queue], done: 'Plan queued. Scenes appear here, and new people and places as drafts in the library.', shown: true,
  });
  return (
    <FormDialog
      title="Plan from an idea" submitLabel="Plan episode" submitIcon="sparkles" onSubmit={() => plan.mutateAsync(undefined)} onClose={onClose}
      description="The writer makes the scenes, and drafts of the characters, clothes, voices, places and props with a first picture. You approve those in the library before any shot is written."
    >
      <Textarea label="Idea" required rows={6} placeholder="Who wants what, and what stands in the way?" value={idea} onChange={(e) => setIdea(e.target.value)} />
      <Input label="Length in seconds" type="number" min={15} max={180} step={5} hint="60 or more earns on TikTok. Above 180 it is no longer a Short." value={seconds} onChange={(e) => setSeconds(e.target.value)} />
    </FormDialog>
  );
}

function NewShotDialog({ projectId, scene, onClose }: { projectId: ID; scene: Scene; onClose: () => void }) {
  const navigate = useNavigate();
  const [title, setTitle] = useState('');
  const create = useAction(() => api.createShot(scene.id, { title }), { stale: [keys.shots(scene.id)], shown: true });
  return (
    <FormDialog
      title="New shot" description="Next you describe the shot and pin the library items in it." submitLabel="Add shot" onClose={onClose}
      onSubmit={async () => { const shot = await create.mutateAsync(undefined); void navigate(`/projects/${projectId}/shots/${shot.id}`); }}
    >
      <Input label="Title" required value={title} onChange={(e) => setTitle(e.target.value)} />
    </FormDialog>
  );
}

export function RunShotDialog({ shot, onClose }: { shot: Shot; onClose: () => void }) {
  const run = useAction((options: RunOptions) => api.runShot(shot.id, options), {
    stale: [['jobs'], keys.queue, keys.shot(shot.id), keys.shots(shot.scene_id)], done: (jobs) => `Shot ${shot.number}: ${plural(jobs.length, 'job')} queued`, shown: true,
  });
  return <RunDialog title={`Run shot ${shot.number}`} submitLabel="Run shot" onRun={run.mutateAsync} onClose={onClose} />;
}

function ShotCard({ projectId, shot }: { projectId: ID; shot: Shot }) {
  const [running, setRunning] = useState(false);
  const outdated = shot.refs.filter((ref) => ref.outdated);
  const take = shot.latest_take;
  return (
    <li className="az-card st-tile st-card--link">
      <Media file={take?.media} alt={`Latest take of shot ${shot.number}`} icon="film" empty={take ? TAKE_STATUS[take.status].label : 'No takes yet'} />
      <div className="st-tile__body">
        <div className="st-inline st-inline--spread">
          <span className="st-meta">Shot {shot.number}</span>
          <StatusBadge info={SHOT_STATUS[shot.status]} />
        </div>
        <Link className="st-cover-link" to={`/projects/${projectId}/shots/${shot.id}`}>{shot.title || `Shot ${shot.number}`}</Link>
        <div className="st-meta"><span>{shot.spec.duration_s} s</span><span>{plural(shot.take_count, 'take')}</span></div>
        <div className="st-chips">
          {shot.refs.length === 0 && <span className="muted">No items pinned</span>}
          {shot.refs.map((ref) => <Badge key={ref.item_id} tone="outline" icon={KINDS[ref.kind].icon}>{ref.item_name}</Badge>)}
        </div>
        {outdated.length > 0 && <Badge tone="warn" icon="history">{plural(outdated.length, 'item')} outdated</Badge>}
        <div className="st-tile__foot">
          <Button size="sm" variant="secondary" icon="play" disabled={shot.status === 'working'} aria-label={`Run shot ${shot.number}`} onClick={() => setRunning(true)}>
            {shot.status === 'working' ? 'Working' : 'Run shot'}
          </Button>
        </div>
      </div>
      {running && <RunShotDialog shot={shot} onClose={() => setRunning(false)} />}
    </li>
  );
}

function SceneBoard({ projectId, scene }: { projectId: ID; scene: Scene }) {
  const shots = useQuery({ queryKey: keys.shots(scene.id), queryFn: () => api.shots(scene.id) });
  const [dialog, setDialog] = useState<'edit' | 'write' | 'add' | 'run' | null>(null);
  const close = () => setDialog(null);
  const run = useAction((options: RunOptions) => api.runScene(scene.id, options), {
    stale: [['jobs'], keys.queue, keys.shots(scene.id)], done: (jobs) => `Scene ${scene.number}: ${plural(jobs.length, 'job')} queued`, shown: true,
  });
  const runnable = (shots.data ?? []).filter((shot) => shot.status === 'draft' || shot.status === 'needs_you').length;
  return (
    <Section
      title={`Scene ${scene.number}: ${scene.title}`} meta={shots.data && <span>{plural(shots.data.length, 'shot')}</span>}
      actions={
        <>
          <Button size="sm" variant="ghost" icon="pencil" onClick={() => setDialog('edit')}>Edit scene</Button>
          <Button size="sm" variant="secondary" icon="sparkles" onClick={() => setDialog('write')}>Write shots</Button>
          <Button size="sm" variant="secondary" icon="plus" onClick={() => setDialog('add')}>Add shot</Button>
          <Button size="sm" icon="play" disabled={runnable === 0} title={runnable === 0 ? 'No draft shots, and none that need you' : undefined} onClick={() => setDialog('run')}>Run scene</Button>
          <DeleteMenu
            of={`scene ${scene.number}`} action="Delete scene" description={`Deletes scene ${scene.number}, its shots and all their takes. The videos move to the trash folder on the server.`}
            run={() => api.deleteScene(scene.id)} stale={[keys.scenes(scene.episode_id), ['projects']]} done={`Scene ${scene.number} deleted`}
          />
        </>
      }
    >
      {scene.description && <p className="st-text muted">{scene.description}</p>}
      <Load query={shots}>
        {(list) => list.length === 0
          ? <EmptyState icon="film" title="No shots yet" description="Write shots from a brief, or add them one by one." />
          : <ul className="st-grid st-grid--shots">{list.map((shot) => <ShotCard key={shot.id} projectId={projectId} shot={shot} />)}</ul>}
      </Load>
      {dialog === 'edit' && <SceneDialog episodeId={scene.episode_id} scene={scene} onClose={close} />}
      {dialog === 'write' && <WriteDialog scene={scene} onClose={close} />}
      {dialog === 'add' && <NewShotDialog projectId={projectId} scene={scene} onClose={close} />}
      {dialog === 'run' && <RunDialog title={`Run scene ${scene.number}`} description={`Runs ${plural(runnable, 'shot')} that are drafts or need you.`} submitLabel="Run scene" onRun={run.mutateAsync} onClose={close} />}
    </Section>
  );
}

export default function Episode() {
  const { projectId = '', episodeId = '' } = useParams();
  const project = useProject(projectId);
  // There is no endpoint for one episode, so it comes from the list.
  const episodes = useEpisodes(projectId);
  const scenes = useScenes(episodeId);
  const [dialog, setDialog] = useState<'edit' | 'scene' | 'plan' | 'run' | null>(null);
  const run = useAction((options: RunOptions) => api.runEpisode(episodeId, options), { stale: [['jobs'], keys.queue, ['scenes']], done: (jobs) => `${plural(jobs.length, 'job')} queued`, shown: true });
  const episode = episodes.data?.find((e) => e.id === episodeId);
  const title = episode ? `${episode.number}. ${episode.title}` : 'Episode';
  const add = <Button icon="plus" onClick={() => setDialog('scene')}>Add scene</Button>;
  return (
    <Page
      title={title} crumbs={[<Link to="/projects">Projects</Link>, <Link to={`/projects/${projectId}`}>{project.data?.name ?? 'Project'}</Link>, title]}
      actions={episode && (
        <>
          <Button variant="secondary" icon="pencil" onClick={() => setDialog('edit')}>Edit episode</Button>{add}
          <Button variant="secondary" icon="play" onClick={() => setDialog('run')}>Run episode</Button>
          <DeleteMenu
            of="this episode" action="Delete episode" description="Deletes the episode with its scenes, shots, takes and exports. The videos move to the trash folder on the server. The library stays."
            run={() => api.deleteEpisode(episode.id)} stale={[['projects']]} done={`Episode ${episode.number} deleted`} leaveTo={`/projects/${projectId}`}
          />
        </>
      )}
    >
      <Load query={episodes}>
        {() => !episode
          ? <Alert tone="bad" title="This episode does not exist" action={<Link to={`/projects/${projectId}`}>Show episodes</Link>}>It is not in this project.</Alert>
          : (
            <>
              {episode.synopsis && <p className="st-text">{episode.synopsis}</p>}
              {scenes.data && scenes.data.length > 0 && <><FinishSection projectId={projectId} episodeId={episodeId} /><ExportSection episodeId={episodeId} /><MusicSection episodeId={episodeId} /></>}
              <Load query={scenes}>
                {(list) => list.length === 0
                  ? <EmptyState icon="clapperboard" title="No scenes yet" description="Give the writer an idea, or add scenes yourself." action={<span className="st-inline"><Button icon="sparkles" onClick={() => setDialog('plan')}>Plan from an idea</Button><Button variant="secondary" icon="plus" onClick={() => setDialog('scene')}>Add scene</Button></span>} />
                  : list.map((scene) => <SceneBoard key={scene.id} projectId={projectId} scene={scene} />)}
              </Load>
              {scenes.data && scenes.data.length > 0 && <PostingSection episodeId={episodeId} />}
            </>
          )}
      </Load>
      {dialog === 'run' && <RunDialog title="Run episode" description="Runs every shot that does not have this quality yet, or that changed since. Approved shots are left alone." submitLabel="Run episode" quality="storyboard" onRun={run.mutateAsync} onClose={() => setDialog(null)} />}
      {dialog === 'plan' && <PlanDialog episodeId={episodeId} onClose={() => setDialog(null)} />}
      {dialog === 'scene' && <SceneDialog episodeId={episodeId} onClose={() => setDialog(null)} />}
      {dialog === 'edit' && episode && <EpisodeDialog projectId={projectId} episode={episode} onClose={() => setDialog(null)} />}
    </Page>
  );
}
