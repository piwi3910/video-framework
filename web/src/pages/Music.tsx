import { useQueries, useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { api } from '../api/client';
import type { RunOptions } from '../api/client';
import { useAction } from '../api/hooks';
import { keys } from '../api/keys';
import type { ID, Music } from '../api/types';
import { Badge, Button, Input, Textarea } from '../azrty';
import { Load, Section } from '../ui/common';
import { DeleteMenu } from '../ui/delete';
import { ago, duration } from '../ui/format';
import { FormDialog } from '../ui/overlay';
import { NOW, ScheduleFields, toRunOptions } from '../ui/schedule';
import { JobChain } from './jobs';

function ComposeDialog({ episodeId, onClose }: { episodeId: ID; onClose: () => void }) {
  const [brief, setBrief] = useState('');
  const [seconds, setSeconds] = useState('');
  const [schedule, setSchedule] = useState(NOW);
  const start = useAction((options: RunOptions) => api.composeMusic(episodeId, { brief: brief.trim(), ...(seconds ? { seconds: Number(seconds) } : {}), ...options }), {
    stale: [keys.music(episodeId), ['jobs'], keys.queue], done: (made) => `Track ${made.number} queued`, shown: true,
  });
  return (
    <FormDialog
      title="Compose music" description="The composer reads the scenes and lines of this episode and makes one instrumental track for it."
      submitLabel={schedule.later ? 'Schedule' : 'Compose'} submitIcon={schedule.later ? 'calendar-clock' : 'music'}
      onSubmit={() => start.mutateAsync(toRunOptions(schedule))} onClose={onClose}
    >
      <Textarea label="Brief" rows={3} maxLength={2000} placeholder="Slow piano and strings, uneasy at first, hopeful at the end" hint="Leave it empty to let the composer decide." value={brief} onChange={(e) => setBrief(e.target.value)} />
      <Input label="Length in seconds" type="number" min={10} max={600} step={1} placeholder="As long as the episode" value={seconds} onChange={(e) => setSeconds(e.target.value)} />
      <ScheduleFields value={schedule} onChange={setSchedule} />
    </FormDialog>
  );
}

/** The two jobs behind a track that is not finished: the plan, then the music. */
function MusicJobs({ item }: { item: Music }) {
  const last = useQuery({ queryKey: keys.job(item.job_id), queryFn: () => api.job(item.job_id) });
  const before = useQueries({ queries: (last.data?.depends_on ?? []).map((id) => ({ queryKey: keys.job(id), queryFn: () => api.job(id) })) });
  return <Load query={last}>{(job) => <JobChain jobs={[...before.flatMap((query) => query.data ?? []), job]} />}</Load>;
}

function Track({ item }: { item: Music }) {
  const stale = [keys.music(item.episode_id), keys.exports(item.episode_id)];
  const choose = useAction(() => api.chooseMusic(item.id), { stale, done: `Exports now use track ${item.number}` });
  return (
    <li className="st-list__row st-track" aria-label={`Track ${item.number}`}>
      <div className="st-list__text">
        <span className="st-inline">Track {item.number}{item.chosen && <Badge tone="good" icon="check">Used in exports</Badge>}</span>
        <span className="muted">{duration(item.seconds * 1000)}, {ago(item.created_at)}{item.brief && `, ${item.brief}`}</span>
        {item.caption && <details className="st-details"><summary>What the composer asked for</summary><p className="st-text st-track__caption muted">{item.caption}</p></details>}
        {!item.media && <MusicJobs item={item} />}
      </div>
      {item.media && <audio src={item.media.url} controls preload="metadata" aria-label={`Play track ${item.number}`} />}
      {item.media && !item.chosen && <Button size="sm" variant="secondary" icon="check" disabled={choose.isPending} aria-label={`Use track ${item.number}`} onClick={() => choose.mutate(undefined)}>Use</Button>}
      <DeleteMenu
        of={`track ${item.number}`} action="Delete track" description={`Deletes track ${item.number}. Exports that already have it stay as they are. The file moves to the trash folder on the server.`}
        run={() => api.deleteMusic(item.id)} stale={stale} done={`Track ${item.number} deleted`}
      />
    </li>
  );
}

export function MusicSection({ episodeId }: { episodeId: ID }) {
  const music = useQuery({ queryKey: keys.music(episodeId), queryFn: () => api.music(episodeId) });
  const [asking, setAsking] = useState(false);
  return (
    <Section title="Music" actions={<Button size="sm" variant="secondary" icon="music" disabled={!music.data} onClick={() => setAsking(true)}>Compose</Button>}>
      <Load query={music}>
        {(list) => list.length === 0
          ? <p className="st-text muted">Compose a track to put music under this episode. Exports lower it while someone speaks.</p>
          : <ul className="st-list az-card">{list.map((item) => <Track key={item.id} item={item} />)}</ul>}
      </Load>
      {asking && <ComposeDialog episodeId={episodeId} onClose={() => setAsking(false)} />}
    </Section>
  );
}
