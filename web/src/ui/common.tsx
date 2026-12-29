import type { UseQueryResult } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { useBlocker } from 'react-router';
import { Alert, Badge, Button, Icon, Skeleton } from '../azrty';
import type { AssetFile } from '../api/types';
import { useShell } from './shell';
import { FormDialog } from './overlay';

export function Page({ crumbs, title, heading, meta, actions, children }: {
  crumbs: ReactNode[];
  /** Browser tab title, and the heading unless `heading` is given. */
  title: string;
  heading?: ReactNode;
  meta?: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
}) {
  const { topbar } = useShell();
  useEffect(() => { document.title = `${title} \u00b7 Azrty Studio`; }, [title]);
  return (
    <>
      {topbar(crumbs)}
      <main id="content" className="st-page" tabIndex={-1}>
        <header className="st-page__head">
          <div className="st-page__title">
            <h1 className="type-h1">{heading ?? title}</h1>
            {meta && <div className="st-meta">{meta}</div>}
          </div>
          {actions && <div className="st-actions">{actions}</div>}
        </header>
        {children}
      </main>
    </>
  );
}

export function Section({ title, meta, actions, children }: { title: string; meta?: ReactNode; actions?: ReactNode; children: ReactNode }) {
  return (
    <section className="st-section" aria-label={title}>
      <div className="st-section__head">
        <h2 className="type-h2">{title}</h2>
        {meta && <div className="st-meta">{meta}</div>}
        {actions && <div className="st-actions">{actions}</div>}
      </div>
      {children}
    </section>
  );
}

export function ErrorNote({ error, title = 'This could not be loaded', onRetry }: { error: Error; title?: string; onRetry?: () => void }) {
  return (
    <Alert tone="bad" title={title} {...(onRetry ? { action: <Button size="sm" variant="secondary" icon="refresh-cw" onClick={onRetry}>Try again</Button> } : {})}>
      {error.message}
    </Alert>
  );
}

function Loading() {
  return <div className="st-loading" role="status" aria-label="Loading"><Skeleton height={20} width="30%" /><Skeleton lines={4} height={14} /></div>;
}

/** Loading and error states for one query. Data that is already there stays visible while it refetches. */
export function Load<T>({ query, loading, children }: { query: UseQueryResult<T, Error>; loading?: ReactNode; children: (data: T) => ReactNode }) {
  if (query.data !== undefined) return children(query.data);
  if (query.isError) return <ErrorNote error={query.error} onRetry={() => void query.refetch()} />;
  return loading ?? <Loading />;
}

export function StatusBadge({ info }: { info: { label: string; tone: Parameters<typeof Badge>[0]['tone']; icon: string } }) {
  return <Badge tone={info.tone ?? 'neutral'} icon={info.icon}>{info.label}</Badge>;
}

export function Media({ file, alt, controls = false, icon = 'image', empty }: {
  file: AssetFile | null | undefined; alt: string; controls?: boolean; icon?: string; empty?: ReactNode;
}) {
  const [broken, setBroken] = useState('');
  if (!file) return <div className="st-media st-media--empty"><Icon name={icon} size={22} />{empty && <span>{empty}</span>}</div>;
  if (broken === file.url) return <div className="st-media st-media--empty"><Icon name="triangle-alert" size={22} /><span>The file could not be shown</span></div>;
  const onError = () => setBroken(file.url);
  if (file.mime.startsWith('video/')) {
    return (
      <div className="st-media">
        <video key={file.url} src={controls ? file.url : `${file.url}#t=0.1`} controls={controls} muted={!controls} playsInline preload="metadata" aria-label={alt} onError={onError} />
        {!controls && <span className="st-media__play"><Icon name="play" size={14} /></span>}
      </div>
    );
  }
  if (file.mime.startsWith('audio/')) {
    return (
      <div className="st-media st-media--empty">
        <Icon name="volume-2" size={22} />
        {controls && <audio src={file.url} controls preload="metadata" aria-label={alt} onError={onError} />}
      </div>
    );
  }
  if (file.mime.startsWith('image/')) return <div className="st-media"><img src={file.url} alt={alt} loading="lazy" onError={onError} /></div>;
  return <div className="st-media st-media--empty"><Icon name="file" size={22} /><span className="mono">{file.name}</span></div>;
}

/**
 * Local edits on top of server data. Fields the user has not touched keep following the server,
 * so a live update never overwrites typing.
 */
export function useDraft<T extends object>(server: T) {
  const [edits, setEdits] = useState<Partial<T>>({});
  const value = { ...server, ...edits };
  const changes: Partial<T> = {};
  for (const key of Object.keys(edits) as (keyof T)[]) {
    if (JSON.stringify(edits[key]) !== JSON.stringify(server[key])) changes[key] = edits[key]!;
  }
  return {
    value,
    changes,
    dirty: Object.keys(changes).length > 0,
    set: (patch: Partial<T>) => setEdits((current) => ({ ...current, ...patch })),
    reset: () => setEdits({}),
  };
}

/** Asks before leaving a page with unsaved edits. */
export function UnsavedGuard({ dirty }: { dirty: boolean }) {
  const blocker = useBlocker(({ currentLocation, nextLocation }) => dirty && currentLocation.pathname !== nextLocation.pathname
    // Edits to something that was just deleted can't be saved any more.
    && !(nextLocation.state as { deleted?: boolean } | null)?.deleted);
  useEffect(() => {
    if (!dirty) return;
    const warn = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [dirty]);
  if (blocker.state !== 'blocked') return null;
  return (
    <FormDialog
      title="Discard your changes" description="You have changes on this page that are not saved."
      submitLabel="Discard changes" danger onSubmit={() => blocker.proceed()} onClose={() => { if (blocker.state === 'blocked') blocker.reset(); }}
    />
  );
}
