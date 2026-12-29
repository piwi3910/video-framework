import { useQuery } from '@tanstack/react-query';
import { api } from '../api/client';
import { useAction } from '../api/hooks';
import { keys } from '../api/keys';
import type { ID, Posting } from '../api/types';
import { Alert, Button, IconButton } from '../azrty';
import { Load, Media, Section } from '../ui/common';
import { ago } from '../ui/format';
import { isActive, JobChain } from './jobs';

function CopyRow({ label, text }: { label: string; text: string }) {
  const copy = useAction(() => navigator.clipboard.writeText(text), { stale: [], done: `${label} copied` });
  return (
    <li className="st-list__row">
      <div className="st-list__text">
        <span className="muted">{label}</span>
        <span className="st-text">{text}</span>
      </div>
      <IconButton icon="copy" label={`Copy ${label.toLowerCase()}`} onClick={() => copy.mutate(undefined)} />
    </li>
  );
}

function Kit({ kit }: { kit: Posting }) {
  const tags = kit.hashtags.join(' ');
  return (
    <>
      <div className="st-pair">
        {kit.titled && <figure className="st-file"><Media file={kit.titled} alt={`Cover with the words ${kit.cover_text}`} controls /><figcaption>Cover with text</figcaption></figure>}
        {kit.cover && <figure className="st-file"><Media file={kit.cover} alt="Cover without text" controls /><figcaption>Cover without text</figcaption></figure>}
      </div>
      <ul className="st-list az-card">
        {kit.titles.map((title, index) => <CopyRow key={index} label={`Title ${index + 1}`} text={title} />)}
        <CopyRow label="YouTube description" text={`${kit.description}\n\n${tags}`} />
        <CopyRow label="TikTok text" text={`${kit.tiktok} ${tags}`} />
        <CopyRow label="Instagram text" text={`${kit.instagram} ${tags}`} />
      </ul>
      <Alert tone="info" title="Say that it is made with AI">YouTube asks for the altered content setting, TikTok for the AI-generated label and Instagram for the AI label. Realistic people and places need it.</Alert>
      <span className="muted">Made {ago(kit.created_at)}</span>
    </>
  );
}

export function PostingSection({ episodeId }: { episodeId: ID }) {
  const state = useQuery({ queryKey: keys.posting(episodeId), queryFn: () => api.posting(episodeId), refetchInterval: (query) => (query.state.data?.job && isActive(query.state.data.job) ? 2000 : false) });
  const make = useAction(() => api.makePosting(episodeId), { stale: [keys.posting(episodeId), ['jobs'], keys.queue], done: 'Posting kit queued' });
  const job = state.data?.job;
  const busy = !!job && isActive(job);
  return (
    <Section title="Posting kit" actions={<Button size="sm" variant="secondary" icon="sparkles" disabled={!state.data || busy || make.isPending} onClick={() => make.mutate(undefined)}>{state.data?.posting ? 'Make a new one' : 'Make posting kit'}</Button>}>
      {job && (busy || job.status === 'failed') && <JobChain jobs={[job]} />}
      <Load query={state}>
        {(now) => now.posting ? <Kit kit={now.posting} /> : <p className="st-text muted">Titles, descriptions, hashtags and a cover for YouTube, TikTok and Instagram, made from the finished episode.</p>}
      </Load>
    </Section>
  );
}
