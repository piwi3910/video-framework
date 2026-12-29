import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { Link } from 'react-router';
import { api } from '../api/client';
import type { JobAction } from '../api/client';
import { useAction } from '../api/hooks';
import { keys } from '../api/keys';
import type { ID, Job } from '../api/types';
import { Alert, Button, CodeBlock, Icon, IconButton, Input, Meter, PropertyList } from '../azrty';
import { ErrorNote, Load, StatusBadge, useDraft } from '../ui/common';
import { ago, DASH, dateTime, duration, toLocalInput } from '../ui/format';
import { JOB_STATUS } from '../ui/labels';
import { FormDialog, SideDrawer } from '../ui/overlay';

export const isActive = (job: Job) => ['waiting', 'ready', 'running', 'paused'].includes(job.status);
const canEdit = (job: Job) => ['waiting', 'ready', 'paused'].includes(job.status);

/** The server reports progress from 0 to 1. */
export const progressPercent = (job: Job) => Math.round(Math.min(1, Math.max(0, job.progress)) * 100);

export function jobActions(job: Job): { action: JobAction; label: string; icon: string }[] {
  const list: { action: JobAction; label: string; icon: string }[] = [];
  if (job.status === 'waiting' || job.status === 'ready') list.push({ action: 'pause', label: 'Pause', icon: 'pause' });
  if (job.status === 'paused') list.push({ action: 'resume', label: 'Resume', icon: 'play' });
  if (job.status === 'failed' || job.status === 'cancelled') list.push({ action: 'retry', label: 'Retry', icon: 'rotate-ccw' });
  if (isActive(job)) list.push({ action: 'cancel', label: 'Cancel', icon: 'x' });
  return list;
}

const DONE: Record<JobAction, string> = { pause: 'Job paused', resume: 'Job resumed', cancel: 'Job cancelled', retry: 'Job queued again' };

export function JobButtons({ job, compact = false }: { job: Job; compact?: boolean }) {
  const [confirming, setConfirming] = useState(false);
  const act = useAction((action: JobAction) => api.jobAction(job.id, action).then(() => action), { stale: [['jobs'], keys.queue], done: (action) => DONE[action] });
  const cancel = useAction(() => api.jobAction(job.id, 'cancel'), { stale: [['jobs'], keys.queue], done: DONE.cancel, shown: true });
  return (
    <>
      {jobActions(job).map(({ action, label, icon }) => {
        const onClick = () => (action === 'cancel' ? setConfirming(true) : act.mutate(action));
        return compact
          ? <IconButton key={action} icon={icon} label={`${label}: ${job.title}`} disabled={act.isPending} onClick={onClick} />
          : <Button key={action} variant="secondary" icon={icon} disabled={act.isPending} onClick={onClick}>{action === 'cancel' ? 'Cancel job' : label}</Button>;
      })}
      {confirming && (
        <FormDialog title="Cancel this job" description={`${job.title}. Jobs that depend on it are cancelled too.`} submitLabel="Cancel job" danger onSubmit={() => cancel.mutateAsync()} onClose={() => setConfirming(false)} />
      )}
    </>
  );
}

export function JobProgress({ job }: { job: Job }) {
  if (job.status !== 'running') return <>{DASH}</>;
  const percent = progressPercent(job);
  return <Meter value={percent} label={`Progress of ${job.title}`} valueLabel={`${percent}%`} className="st-progress" />;
}

/** Orders jobs so that each one comes after the jobs it depends on. */
export function inChainOrder(jobs: Job[]): Job[] {
  const byId = new Map(jobs.map((job) => [job.id, job]));
  const done = new Set<ID>();
  const result: Job[] = [];
  function visit(job: Job) {
    if (done.has(job.id)) return;
    done.add(job.id);
    for (const id of job.depends_on) {
      const dependency = byId.get(id);
      if (dependency) visit(dependency);
    }
    result.push(job);
  }
  [...jobs].sort((a, b) => a.created_at.localeCompare(b.created_at)).forEach(visit);
  return result;
}

export function JobChain({ jobs }: { jobs: Job[] }) {
  const [open, setOpen] = useState<ID | null>(null);
  return (
    <>
      <ol className="st-chain">
        {inChainOrder(jobs).map((job) => (
          <li key={job.id}>
            <button type="button" className="st-chain__item" onClick={() => setOpen(job.id)}>
              <span className="st-chain__line">
                <span className="st-chain__title">{job.title || job.type}</span>
                <StatusBadge info={JOB_STATUS[job.status]} />
              </span>
              <span className="st-meta">
                <span className="mono">{job.model_name || 'No model'}</span>
                <span>{jobTiming(job)}</span>
              </span>
              {job.status === 'running' && <Meter value={progressPercent(job)} label="Progress" valueLabel={`${progressPercent(job)}%`} />}
              {job.error && <span className="st-error-text">{job.error}</span>}
            </button>
          </li>
        ))}
      </ol>
      {open && <JobDrawer id={open} onClose={() => setOpen(null)} />}
    </>
  );
}

export function jobTiming(job: Job): string {
  if (job.started_at && job.finished_at) return `Took ${duration(Date.parse(job.finished_at) - Date.parse(job.started_at))}`;
  if (job.status === 'running') return `Started ${ago(job.started_at).toLowerCase()}`;
  if (isActive(job) && job.run_after && Date.parse(job.run_after) > Date.now()) return `Not before ${dateTime(job.run_after)}`;
  if (job.status === 'waiting') return 'Waits for earlier jobs';
  return `Added ${ago(job.created_at).toLowerCase()}`;
}

function show(value: unknown): string {
  return typeof value === 'string' ? value : JSON.stringify(value, null, 2);
}
const isEmpty = (value: unknown) => value === null || value === undefined || value === '' || (typeof value === 'object' && Object.keys(value).length === 0);

export function JobDrawer({ id, onClose }: { id: ID; onClose: () => void }) {
  // Following a dependency replaces the job in the same drawer.
  const [current, setCurrent] = useState(id);
  const query = useQuery({ queryKey: keys.job(current), queryFn: () => api.job(current) });
  const job = query.data;
  return (
    <SideDrawer title={job?.title || 'Job'} description={<span className="mono">{current}</span>} onClose={onClose} footer={job && jobActions(job).length > 0 ? <JobButtons job={job} /> : undefined}>
      {current !== id && <div><Button size="sm" variant="ghost" icon="chevron-left" onClick={() => setCurrent(id)}>Back</Button></div>}
      <Load query={query}>{(data) => <JobDetails key={data.id} job={data} onOpen={setCurrent} />}</Load>
    </SideDrawer>
  );
}

function JobDetails({ job, onOpen }: { job: Job; onOpen: (id: ID) => void }) {
  const draft = useDraft({ priority: String(job.priority), run_after: toLocalInput(job.run_after) });
  const save = useAction(
    () => {
      const priority = Number(draft.value.priority);
      if (draft.value.priority.trim() === '' || !Number.isInteger(priority)) throw new Error('Priority must be a whole number.');
      return api.updateJob(job.id, {
        ...(draft.changes.priority !== undefined ? { priority } : {}),
        ...(draft.changes.run_after !== undefined ? { run_after: draft.value.run_after ? new Date(draft.value.run_after).toISOString() : null } : {}),
      });
    },
    { stale: [['jobs']], done: 'Job updated', shown: true },
  );
  return (
    <>
      {job.error && <Alert tone="bad" title="The job stopped with an error">{job.error}</Alert>}
      <PropertyList
        items={[
          { label: 'Status', value: <StatusBadge info={JOB_STATUS[job.status]} /> },
          ...(job.status === 'running' ? [{ label: 'Progress', value: <Meter value={progressPercent(job)} label="Progress" valueLabel={`${progressPercent(job)}%`} /> }] : []),
          { label: 'Step', value: job.type, mono: true },
          { label: 'Agent', value: job.agent ?? DASH, mono: true },
          { label: 'Model', value: job.model_name || DASH, mono: true },
          { label: 'Attempts', value: `${job.attempts} of ${job.max_attempts}` },
          { label: 'Added', value: dateTime(job.created_at) },
          { label: 'Started', value: dateTime(job.started_at) },
          { label: 'Finished', value: dateTime(job.finished_at) },
          {
            label: 'For',
            value: job.shot_id ? <Link to={`/projects/${job.project_id}/shots/${job.shot_id}`}>Open shot</Link>
              : job.item_id ? <Link to={`/projects/${job.project_id}/library/${job.item_id}`}>Open item</Link>
              : job.project_id ? <Link to={`/projects/${job.project_id}`}>Open project</Link> : DASH,
          },
        ]}
      />
      {canEdit(job) && (
        <form className="st-form" onSubmit={(event) => { event.preventDefault(); save.mutate(undefined, { onSuccess: draft.reset }); }}>
          <div className="st-pair">
            <Input label="Priority" type="number" step={1} hint="Higher numbers run first" value={draft.value.priority} onChange={(e) => draft.set({ priority: e.target.value })} />
            <Input label="Not before" type="datetime-local" hint="Empty means as soon as possible" value={draft.value.run_after} onChange={(e) => draft.set({ run_after: e.target.value })} />
          </div>
          {save.isError && <ErrorNote error={save.error} title="The job was not changed" />}
          <div><Button type="submit" size="sm" variant="secondary" icon="save" disabled={!draft.dirty || save.isPending}>Save</Button></div>
        </form>
      )}
      <div className="st-stack">
        <h3 className="az-field__label">Depends on</h3>
        {job.depends_on.length === 0 ? <span className="muted">Nothing. It can start on its own.</span> : (
          <ul className="st-plain">{job.depends_on.map((id) => <li key={id}><Dependency id={id} onOpen={onOpen} /></li>)}</ul>
        )}
      </div>
      <div className="st-stack">
        <h3 className="az-field__label">Input</h3>
        {isEmpty(job.input) ? <span className="muted">{DASH}</span> : <CodeBlock title="input" code={show(job.input)} copyable maxHeight={320} />}
      </div>
      <div className="st-stack">
        <h3 className="az-field__label">Output</h3>
        {isEmpty(job.output) ? <span className="muted">{isActive(job) ? 'Appears when the job finishes.' : DASH}</span> : <CodeBlock title="output" code={show(job.output)} copyable maxHeight={320} />}
      </div>
    </>
  );
}

function Dependency({ id, onOpen }: { id: ID; onOpen: (id: ID) => void }) {
  const { data } = useQuery({ queryKey: keys.job(id), queryFn: () => api.job(id) });
  return (
    <button type="button" className="st-chain__item" onClick={() => onOpen(id)}>
      <span className="st-chain__line">
        <span className="st-chain__title">{data ? data.title || data.type : <span className="mono">{id}</span>}</span>
        {data ? <StatusBadge info={JOB_STATUS[data.status]} /> : <Icon name="chevron-right" size={14} />}
      </span>
    </button>
  );
}
