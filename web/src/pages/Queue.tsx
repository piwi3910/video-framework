import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useSearchParams } from 'react-router';
import { api } from '../api/client';
import type { JobFilter } from '../api/client';
import { useAction, useModels } from '../api/hooks';
import { keys } from '../api/keys';
import type { ID, Job, JobStatus, Pool } from '../api/types';
import { Alert, Button, EmptyState, Meter, Select, Table } from '../azrty';
import { Load, Page, Section, StatusBadge } from '../ui/common';
import { ago, DASH, dateTime, fileSize, plural } from '../ui/format';
import { ALL_JOB_STATUSES, JOB_STATUS } from '../ui/labels';
import { JobButtons, JobDrawer, JobProgress, jobTiming } from './jobs';

const PAGE_SIZE = 100;

function PoolCard({ pool }: { pool: Pool }) {
  const models = useModels();
  const loaded = models.data?.find((model) => model.id === pool.loaded_model_id);
  const again = useAction(() => api.updatePool(pool.id, { problem: '' }), { stale: [keys.pools, keys.queue], done: `${pool.name} is in use again` });
  return (
    <div className="az-card st-card">
      <h3 className="st-card__title">{pool.name}</h3>
      <Meter value={pool.running} max={Math.max(pool.slots, 1)} label="Slots in use" valueLabel={`${pool.running} of ${pool.slots}`} />
      <div className="st-meta"><span>Loaded model</span><span className="mono">{loaded?.name ?? pool.loaded_model_id ?? DASH}</span></div>
      {pool.problem && (
        <Alert tone="bad" title="Not in use">
          {pool.problem}. Its jobs moved to other cards. Restart the machine or check the card first.
          <div className="st-actions"><Button size="sm" variant="secondary" disabled={again.isPending} onClick={() => again.mutate(undefined)}>Use it again</Button></div>
        </Alert>
      )}
    </div>
  );
}

function BackupCard() {
  const backup = useQuery({ queryKey: keys.backup, queryFn: api.backup, refetchInterval: (query) => (query.state.data?.running ? 2000 : 60_000) });
  const now = useAction(api.backupNow, { stale: [keys.backup], done: 'Backup started' });
  const b = backup.data;
  if (!b) return null;
  return (
    <Section title="Backup" actions={b.on && <Button size="sm" variant="secondary" icon="save" disabled={b.running || now.isPending} onClick={() => now.mutate(undefined)}>{b.running ? 'Backing up' : 'Back up now'}</Button>}>
      {b.error && <Alert tone="bad" title="The last backup failed">{b.error}</Alert>}
      <p className="st-text muted">
        {!b.on ? 'Backups are off. Start the server with a backup folder on another disk.'
          : b.at ? `Every night at 4, checked after copying. Last good one: ${ago(b.at).toLowerCase()}, ${plural(b.files, 'file')}, ${fileSize(b.bytes)}.`
            : 'Every night at 4. The first one starts within a minute.'}
      </p>
    </Section>
  );
}

export default function Queue() {
  const [params, setParams] = useSearchParams();
  const [limit, setLimit] = useState(PAGE_SIZE);
  const [open, setOpen] = useState<ID | null>(null);
  const status = ALL_JOB_STATUSES.find((s) => s === params.get('status'));
  const project = params.get('project') ?? '';
  const filter: JobFilter = { limit, ...(status ? { status } : {}), ...(project ? { project_id: project } : {}) };

  const queue = useQuery({ queryKey: keys.queue, queryFn: api.queue });
  const projects = useQuery({ queryKey: keys.projects, queryFn: api.projects });
  const jobs = useQuery({ queryKey: keys.jobs(filter), queryFn: () => api.jobs(filter), placeholderData: keepPreviousData });
  const setPaused = useAction(api.setQueuePaused, { stale: [keys.queue], done: (state) => (state.paused ? 'Queue paused. Running jobs finish.' : 'Queue resumed') });

  function setFilter(name: 'status' | 'project', value: string) {
    setLimit(PAGE_SIZE);
    setParams((current) => {
      if (value) current.set(name, value); else current.delete(name);
      return current;
    }, { replace: true });
  }
  const projectName = (id: ID) => projects.data?.find((p) => p.id === id)?.name ?? DASH;

  return (
    <Page
      title="Queue" crumbs={['Queue']}
      actions={queue.data && (
        <Button variant={queue.data.paused ? 'primary' : 'secondary'} icon={queue.data.paused ? 'play' : 'pause'} disabled={setPaused.isPending} onClick={() => setPaused.mutate(!queue.data.paused)}>
          {queue.data.paused ? 'Resume queue' : 'Pause queue'}
        </Button>
      )}
    >
      <Load query={queue}>
        {(state) => (
          <>
            {state.paused && <Alert tone="warn" title="The queue is paused">Running jobs finish. Nothing new starts until you resume it.</Alert>}
            <Section title="Pools">
              {state.pools.length === 0
                ? <EmptyState icon="server" title="No pools yet" description="Jobs need a pool with free slots. Add one under Agents and models." />
                : <div className="st-grid st-grid--pools">{state.pools.map((pool) => <PoolCard key={pool.id} pool={pool} />)}</div>}
            </Section>
            <BackupCard />
          </>
        )}
      </Load>

      <Section title="Jobs">
        <div className="st-filters">
          <div className="st-counts" role="group" aria-label="Filter by status">
            <button type="button" className="st-count" aria-pressed={!status} onClick={() => setFilter('status', '')}>All</button>
            {ALL_JOB_STATUSES.map((s: JobStatus) => (
              <button key={s} type="button" className="st-count" aria-pressed={status === s} onClick={() => setFilter('status', status === s ? '' : s)}>
                {JOB_STATUS[s].label} <b>{queue.data?.counts[s] ?? DASH}</b>
              </button>
            ))}
          </div>
          <Select
            size="sm" aria-label="Filter by project" value={project} onChange={(e) => setFilter('project', e.target.value)}
            options={[{ value: '', label: 'All projects' }, ...(projects.data ?? []).map((p) => ({ value: p.id, label: p.name }))]}
          />
        </div>
        <Load query={jobs}>
          {(list) => list.length === 0 ? (
            status || project
              ? <EmptyState icon="search" title="No jobs match" description="Clear the filters to see every job." action={<Button variant="secondary" onClick={() => setParams({}, { replace: true })}>Clear filters</Button>} />
              : <EmptyState icon="list-ordered" title="No jobs yet" description="Run a shot or generate a picture, and its jobs show up here." />
          ) : (
            <>
              <Table<Job>
                rows={list}
                columns={[
                  { key: 'title', label: 'Job', render: (job) => (
                    <div className="st-job-cell"><button type="button" className="st-link" onClick={() => setOpen(job.id)}>{job.title || job.type}</button><small>{projectName(job.project_id)}</small></div>
                  ) },
                  { key: 'status', label: 'Status', render: (job) => <StatusBadge info={JOB_STATUS[job.status]} /> },
                  { key: 'progress', label: 'Progress', width: 130, render: (job) => <JobProgress job={job} /> },
                  { key: 'model_name', label: 'Model', mono: true, render: (job) => job.model_name || DASH },
                  { key: 'priority', label: 'Priority', align: 'right' },
                  { key: 'time', label: 'Time', render: (job) => <span title={`Added ${dateTime(job.created_at)}`}>{jobTiming(job)}<small>{job.finished_at ? ago(job.finished_at) : null}</small></span> },
                  { key: 'actions', label: 'Actions', align: 'right', render: (job) => <span className="st-row-actions"><JobButtons job={job} compact /></span> },
                ]}
              />
              {list.length >= limit && <div><Button variant="secondary" onClick={() => setLimit(limit + PAGE_SIZE)}>Show more</Button></div>}
            </>
          )}
        </Load>
      </Section>
      {open && <JobDrawer id={open} onClose={() => setOpen(null)} />}
    </Page>
  );
}
