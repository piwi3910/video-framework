import { useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router';
import { api } from '../api/client';
import { useAction, useEpisodes, useProject } from '../api/hooks';
import { keys } from '../api/keys';
import type { Episode, ID } from '../api/types';
import { Button, EmptyState, Input, Tabs, Textarea } from '../azrty';
import { Load, Page } from '../ui/common';
import { DASH } from '../ui/format';
import { DeleteMenu } from '../ui/delete';
import { FormDialog } from '../ui/overlay';
import { Library } from './Library';
import { ProjectAgents } from './ProjectAgents';
import { ProjectDialog } from './Projects';

export function EpisodeDialog({ projectId, episode, onClose }: { projectId: ID; episode?: Episode; onClose: () => void }) {
  const [title, setTitle] = useState(episode?.title ?? '');
  const [synopsis, setSynopsis] = useState(episode?.synopsis ?? '');
  const save = useAction((body: { title: string; synopsis: string }) => (episode ? api.updateEpisode(episode.id, body) : api.createEpisode(projectId, body)), {
    stale: [keys.episodes(projectId)], done: episode ? 'Episode saved' : 'Episode added', shown: true,
  });
  return (
    <FormDialog title={episode ? 'Edit episode' : 'New episode'} submitLabel={episode ? 'Save' : 'Add episode'} onSubmit={() => save.mutateAsync({ title, synopsis })} onClose={onClose}>
      <Input label="Title" required value={title} onChange={(e) => setTitle(e.target.value)} />
      <Textarea label="Synopsis" rows={4} value={synopsis} onChange={(e) => setSynopsis(e.target.value)} />
    </FormDialog>
  );
}

function Episodes({ projectId }: { projectId: ID }) {
  const episodes = useEpisodes(projectId);
  const [adding, setAdding] = useState(false);
  const add = <Button icon="plus" onClick={() => setAdding(true)}>New episode</Button>;
  return (
    <>
      <Load query={episodes}>
        {(list) => list.length === 0
          ? <EmptyState icon="film" title="No episodes yet" description="An episode holds scenes, and scenes hold shots. Add the first episode to start planning." action={add} />
          : (
            <>
              <div className="st-actions">{add}</div>
              <ul className="st-list az-card">
                {list.map((episode) => (
                  <li key={episode.id} className="st-list__row st-card--link">
                    <span className="st-number mono">{episode.number}</span>
                    <div className="st-list__text">
                      <Link className="st-cover-link" to={`/projects/${projectId}/episodes/${episode.id}`}>{episode.title}</Link>
                      <span className="st-clamp muted">{episode.synopsis || 'No synopsis'}</span>
                    </div>
                  </li>
                ))}
              </ul>
            </>
          )}
      </Load>
      {adding && <EpisodeDialog projectId={projectId} onClose={() => setAdding(false)} />}
    </>
  );
}

const TABS = [{ id: 'episodes', label: 'Episodes' }, { id: 'library', label: 'Library' }, { id: 'agents', label: 'Agents' }];

export default function Project({ tab }: { tab: 'episodes' | 'library' | 'agents' }) {
  const { projectId = '' } = useParams();
  const navigate = useNavigate();
  const project = useProject(projectId);
  const [editing, setEditing] = useState(false);
  const data = project.data;
  const name = data?.name ?? 'Project';
  return (
    <Page
      title={name} crumbs={[<Link to="/projects">Projects</Link>, name]}
      meta={data && <><span>{data.aspect || DASH}</span><span>{data.language || DASH}</span><span className="mono">{data.slug}</span></>}
      actions={data && (
        <>
          <Button variant="secondary" icon="pencil" onClick={() => setEditing(true)}>Edit project</Button>
          <DeleteMenu
            of="this project" action="Delete project" description="Deletes the project with its library, episodes, takes and exports. Its folder moves to the trash folder on the server." confirm={data.slug}
            run={() => api.deleteProject(projectId, data.slug)} stale={[keys.projects]} done={`${data.name} deleted`} leaveTo="/projects"
          />
        </>
      )}
    >
      <Load query={project}>
        {() => (
          <>
            <Tabs items={TABS} value={tab} onChange={(id) => void navigate(`/projects/${projectId}/${id}`)} />
            {tab === 'episodes' && <Episodes projectId={projectId} />}
            {tab === 'library' && <Library projectId={projectId} />}
            {tab === 'agents' && <ProjectAgents projectId={projectId} />}
          </>
        )}
      </Load>
      {editing && data && <ProjectDialog project={data} onClose={() => setEditing(false)} />}
    </Page>
  );
}
