import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { Link, useNavigate } from 'react-router';
import { api } from '../api/client';
import type { ProjectInput } from '../api/client';
import { useAction } from '../api/hooks';
import { keys } from '../api/keys';
import type { Project } from '../api/types';
import { Button, EmptyState, Input, Select, Textarea } from '../azrty';
import { Load, Page } from '../ui/common';
import { ago, DASH } from '../ui/format';
import { FormDialog } from '../ui/overlay';

const ASPECTS = [
  { value: '9:16', label: '9:16 for Shorts, TikTok and Reels' },
  { value: '16:9', label: '16:9 for normal YouTube videos' },
  { value: '1:1', label: '1:1 square' },
];

// Asking for "photorealistic" gives a computer-made look. Naming a camera and one light does not.
const REAL_LOOK = 'Real camera footage, not a render: 50mm lens, true colours, light film grain, one light source with natural soft shadows';

export function ProjectDialog({ project, onClose }: { project?: Project; onClose: () => void }) {
  const navigate = useNavigate();
  const [form, setForm] = useState({
    name: project?.name ?? '', description: project?.description ?? '', style: project?.style ?? REAL_LOOK,
    aspect: project?.aspect || '9:16', language: project?.language ?? '',
  });
  const save = useAction((body: ProjectInput) => (project ? api.updateProject(project.id, body) : api.createProject(body)), {
    stale: [keys.projects], done: project ? 'Project saved' : 'Project created', shown: true,
  });
  const set = (patch: Partial<typeof form>) => setForm({ ...form, ...patch });
  const aspects = ASPECTS.some((a) => a.value === form.aspect) ? ASPECTS : [...ASPECTS, { value: form.aspect, label: form.aspect }];

  async function submit() {
    if (!form.name.trim()) throw new Error('Give the project a name.');
    const { language, ...rest } = form;
    // On create, an empty language leaves the server's default in place.
    const saved = await save.mutateAsync(project || language ? form : rest);
    if (!project) void navigate(`/projects/${saved.id}`);
  }

  return (
    <FormDialog
      title={project ? 'Edit project' : 'New project'} submitLabel={project ? 'Save' : 'Create project'} onSubmit={submit} onClose={onClose}
      {...(project ? {} : { description: 'All episodes in a project share one library of characters, places and props.' })}
    >
      <Input label="Name" required value={form.name} onChange={(e) => set({ name: e.target.value })} />
      <Textarea label="Description" rows={3} value={form.description} onChange={(e) => set({ description: e.target.value })} />
      <Textarea label="Visual style" rows={2} hint="How every shot should look" value={form.style} onChange={(e) => set({ style: e.target.value })} />
      <div className="st-pair">
        <Select label="Aspect ratio" options={aspects} value={form.aspect} onChange={(e) => set({ aspect: e.target.value })} />
        <Input label="Language" hint="Spoken language, for example en" value={form.language} onChange={(e) => set({ language: e.target.value })} />
      </div>
    </FormDialog>
  );
}

export default function Projects() {
  const projects = useQuery({ queryKey: keys.projects, queryFn: api.projects });
  const [creating, setCreating] = useState(false);
  const create = <Button icon="plus" onClick={() => setCreating(true)}>New project</Button>;
  return (
    <Page title="Projects" crumbs={['Projects']} actions={projects.data?.length ? create : undefined}>
      <Load query={projects}>
        {(list) => list.length === 0
          ? <EmptyState icon="clapperboard" title="No projects yet" description="A project keeps the characters, places and episodes of one production together. Create one to start." action={create} />
          : (
            <ul className="st-grid st-grid--projects">
              {list.map((project) => (
                <li key={project.id} className="az-card st-card st-card--link">
                  <h2 className="st-card__title"><Link to={`/projects/${project.id}`} className="st-cover-link">{project.name}</Link></h2>
                  <p className="st-clamp muted">{project.description || 'No description'}</p>
                  <div className="st-meta"><span>{project.aspect || DASH}</span><span>{project.language || DASH}</span><span>Changed {ago(project.updated_at).toLowerCase()}</span></div>
                </li>
              ))}
            </ul>
          )}
      </Load>
      {creating && <ProjectDialog onClose={() => setCreating(false)} />}
    </Page>
  );
}
