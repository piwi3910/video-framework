import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { Link } from 'react-router';
import { api } from '../api/client';
import { useAction } from '../api/hooks';
import { keys } from '../api/keys';
import type { Finish, FinishNote, ID } from '../api/types';
import { Alert, Button, Checkbox } from '../azrty';
import { Load, Section } from '../ui/common';
import { ago, plural } from '../ui/format';
import { FormDialog } from '../ui/overlay';

function FinishDialog({ episodeId, onClose }: { episodeId: ID; onClose: () => void }) {
  const [replace, setReplace] = useState(false);
  const start = useAction(() => api.startFinish(episodeId, replace), { stale: [keys.finish(episodeId), ['jobs'], keys.queue], done: 'The studio is finishing this episode', shown: true });
  return (
    <FormDialog
      title="Finish episode" submitLabel="Finish episode" submitIcon="sparkles" onSubmit={() => start.mutateAsync(undefined)} onClose={onClose}
      description="Makes every shot that is missing, compares it with its text and with the shots next to it, and makes it again when something is wrong. Then it makes the film, checks that too, and writes the posting kit. Mistakes are looked for in quick drafts first."
    >
      <Checkbox
        label="Also make shots again that I approved" checked={replace} onChange={(e) => setReplace(e.target.checked)}
        hint="Only when a check finds a mistake. Your approved take stays in the list."
      />
    </FormDialog>
  );
}

function Notes({ projectId, title, notes }: { projectId: ID; title: string; notes: FinishNote[] }) {
  if (notes.length === 0) return null;
  return (
    <details className="st-list__text" open={title.startsWith('Still')}>
      <summary>{title} ({notes.length})</summary>
      <ul className="st-list az-card">
        {notes.map((note, index) => (
          <li key={index} className="st-list__row">
            <div className="st-list__text">
              {note.shot_id ? <Link to={`/projects/${projectId}/shots/${note.shot_id}`}>{note.shot}</Link> : <strong>{note.shot}</strong>}
              <span className="st-text">{note.found}</span>
              <span className="muted">{note.did}, {ago(note.at)}</span>
            </div>
          </li>
        ))}
      </ul>
    </details>
  );
}

function Report({ projectId, finish }: { projectId: ID; finish: Finish }) {
  const tone = finish.status === 'working' ? 'info' : finish.status === 'stopped' || finish.open.length > 0 ? 'warn' : 'good';
  const title = finish.status === 'working' ? 'The studio is working on it' : finish.status === 'stopped' ? 'It stopped' : 'Finished';
  return (
    <>
      <Alert tone={tone} title={title}>{finish.step}. Started {ago(finish.started_at)}.</Alert>
      <Notes projectId={projectId} title="Still wrong" notes={finish.open} />
      <Notes projectId={projectId} title="Found and repaired" notes={finish.fixed} />
    </>
  );
}

export function FinishSection({ projectId, episodeId }: { projectId: ID; episodeId: ID }) {
  const [asking, setAsking] = useState(false);
  const state = useQuery({ queryKey: keys.finish(episodeId), queryFn: () => api.finish(episodeId), refetchInterval: (query) => (query.state.data?.finish?.status === 'working' ? 4000 : false) });
  const stop = useAction(() => api.stopFinish(episodeId), { stale: [keys.finish(episodeId)], done: 'Jobs that run will end, and nothing new starts' });
  const finish = state.data?.finish;
  const busy = finish?.status === 'working';
  return (
    <Section
      title="Finish episode" meta={finish && finish.fixed.length > 0 && <span>{plural(finish.fixed.length, 'repair')}</span>}
      actions={busy
        ? <Button size="sm" variant="secondary" icon="x" disabled={stop.isPending} onClick={() => stop.mutate(undefined)}>Stop</Button>
        : <Button size="sm" icon="sparkles" disabled={!state.data} onClick={() => setAsking(true)}>{finish ? 'Check and finish again' : 'Finish episode'}</Button>}
    >
      <Load query={state}>
        {(now) => now.finish ? <Report projectId={projectId} finish={now.finish} /> : <p className="st-text muted">The studio makes, checks and repairs every shot and the film by itself, and tells you what it found.</p>}
      </Load>
      {asking && <FinishDialog episodeId={episodeId} onClose={() => setAsking(false)} />}
    </Section>
  );
}
