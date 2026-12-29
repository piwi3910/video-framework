import { useQuery } from '@tanstack/react-query';
import { createContext, use, useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { matchPath, useLocation } from 'react-router';
import { api } from '../api/client';
import { useAction } from '../api/hooks';
import { keys } from '../api/keys';
import type { AgentRole, AssetFile, ChatTarget, ID, Message, Quality } from '../api/types';
import { Alert, Button, Icon, IconButton, Select } from '../azrty';
import { MarkDialog } from './annotate';
import type { Drawable, Marked } from './annotate';
import { ErrorNote } from './common';
import { ago } from './format';

const NAMES: Partial<Record<AgentRole, string>> = {
  writer: 'Writer', renderer: 'Picture and camera', casting: 'Casting', reviewer: 'Reviewer', rule_checker: 'Rule checker', repair: 'Repair',
};
const HELLO: Partial<Record<AgentRole, string>> = {
  writer: 'Talk about the story, the order of the shots or what people say.',
  renderer: 'Talk about framing, camera, light and what happens in this shot.',
  casting: 'Say what should change about this person, place or thing.',
  reviewer: 'Ask what is wrong in a picture, or point at it.',
  rule_checker: 'Turn a comment into a rule that every take is checked against.',
  repair: 'Ask what to change so the next take works.',
};
const AGENTS: Record<ChatTarget, AgentRole[]> = {
  episode: ['writer', 'reviewer'], shot: ['renderer', 'writer', 'reviewer', 'repair'], item: ['casting', 'rule_checker'],
};

export interface Place { projectId: ID; target: ChatTarget; targetId: ID }

/** The conversation follows the page: an episode, a shot or a library item. */
export function placeOf(pathname: string): Place | null {
  for (const [part, target] of [['episodes', 'episode'], ['shots', 'shot'], ['library', 'item']] as const) {
    const match = matchPath(`/projects/:projectId/${part}/:targetId`, pathname);
    if (match) return { projectId: match.params.projectId!, target, targetId: match.params.targetId! };
  }
  return null;
}

interface Chat { place: Place | null; open: boolean; toggle: () => void; mark: (target: Drawable) => void }
const ChatContext = createContext<Chat>({ place: null, open: false, toggle: () => undefined, mark: () => undefined });
export const useChat = () => use(ChatContext);

const saved = () => { try { return localStorage.getItem('studio-chat') !== 'closed'; } catch { return true; } };

export function ChatProvider({ children }: { children: (panel: ReactNode) => ReactNode }) {
  const { pathname } = useLocation();
  const place = useMemo(() => placeOf(pathname), [pathname]);
  const [open, setOpen] = useState(() => saved() && !window.matchMedia?.('(max-width: 1100px)').matches);
  const [drawing, setDrawing] = useState<Drawable | null>(null);
  const [marked, setMarked] = useState<{ for: string; value: Marked } | null>(null);
  const show = (next: boolean) => {
    setOpen(next);
    try { localStorage.setItem('studio-chat', next ? 'open' : 'closed'); } catch { /* private mode */ }
  };
  const value = useMemo<Chat>(() => ({ place, open: open && !!place, toggle: () => show(!open), mark: setDrawing }), [place, open]);
  return (
    <ChatContext value={value}>
      {children(place && open && (
        <Panel key={place.targetId} place={place} marked={marked?.for === place.targetId ? marked.value : null} onMarked={(m) => setMarked(m && { for: place.targetId, value: m })} onClose={() => show(false)} />
      ))}
      {drawing && place && <MarkDialog target={drawing} onDone={(m) => { setMarked({ for: place.targetId, value: m }); show(true); }} onClose={() => setDrawing(null)} />}
    </ChatContext>
  );
}

/** Opens a picture, or the moment a video is paused at, for drawing. */
export function MarkButton({ file, label }: { file: AssetFile; label: string }) {
  const { mark, place } = useChat();
  if (!place || !/^(image|video)\//.test(file.mime)) return null;
  const video = file.mime.startsWith('video/');
  return (
    <Button size="sm" variant="secondary" icon="pencil" aria-label={`Mark ${label}`} title={video ? 'Pause the video where you see it, then mark it' : undefined}
      onClick={() => mark({ url: file.url, video, time: video ? [...document.querySelectorAll('video')].find((v) => v.getAttribute('src') === file.url)?.currentTime ?? 0 : 0 })}>
      Mark
    </Button>
  );
}

function Proposal({ message }: { message: Message }) {
  const [asked, setAsked] = useState<Quality | 'none' | null>(null);
  const apply = useAction((quality: Quality | undefined) => api.applyMessage(message.id, quality), {
    stale: [['chat', message.target_id], ['shots'], ['scenes'], ['items'], ['projects'], ['jobs'], keys.queue], shown: true,
  });
  const run = (quality?: Quality) => { setAsked(quality ?? 'none'); apply.mutate(quality); };
  const edits = message.changes.some((c) => c.shot_id && !['new_take', 'remove_shot', 'move_shot'].includes(c.op)) || message.changes.some((c) => c.op === 'add_shot');
  return (
    <div className="st-proposal">
      <ul>
        {message.changes.map((change, i) => (
          <li key={i}>
            <strong>{change.label}</strong>
            {change.before && <del>{change.before}</del>}
            <ins>{change.after}</ins>
          </li>
        ))}
      </ul>
      {message.state === 'applied' ? <span className="st-inline muted"><Icon name="check" size={13} />Applied</span> : (
        <div className="st-actions">
          <Button size="sm" icon="check" disabled={apply.isPending} onClick={() => run()}>{apply.isPending && asked === 'none' ? 'Applying' : 'Apply'}</Button>
          {edits && <Button size="sm" variant="secondary" icon="image" disabled={apply.isPending} onClick={() => run('storyboard')}>Apply and sketch</Button>}
          {edits && <Button size="sm" variant="secondary" icon="zap" disabled={apply.isPending} onClick={() => run('draft')}>Apply and draft</Button>}
        </div>
      )}
      {apply.isError && <ErrorNote error={apply.error} title="This was not applied" />}
    </div>
  );
}

function Bubble({ message, name }: { message: Message; name: string }) {
  const you = message.author === 'you';
  return (
    <li className={`st-msg${you ? ' st-msg--you' : ''}`} aria-label={you ? 'You' : name}>
      {message.marked && <img src={message.marked.url} alt="The picture with your marks" loading="lazy" />}
      {message.state === 'thinking' && <span className="muted" role="status">{name} is thinking</span>}
      {message.text && <p>{message.text}</p>}
      {message.state === 'error' && <Alert tone="bad" title="No answer">{message.error} Send your comment again.</Alert>}
      {message.changes.length > 0 && <Proposal message={message} />}
      {message.state !== 'thinking' && <span className="st-msg__time">{ago(message.created_at)}</span>}
    </li>
  );
}

function Panel({ place, marked, onMarked, onClose }: { place: Place; marked: Marked | null; onMarked: (marked: Marked | null) => void; onClose: () => void }) {
  const { projectId, target, targetId } = place;
  const agents = AGENTS[target];
  const [agent, setAgent] = useState<AgentRole>(agents[0]!);
  const [text, setText] = useState('');
  const name = NAMES[agent]!;
  const thread = useQuery({ queryKey: keys.thread(agent, targetId), queryFn: () => api.thread(projectId, agent, targetId) });
  const say = useAction((body: Parameters<typeof api.say>[1]) => api.say(projectId, body), { stale: [keys.thread(agent, targetId)], shown: true });
  const list = useRef<HTMLUListElement>(null);
  const messages = thread.data ?? [];
  const last = messages.at(-1);
  const thinking = last?.state === 'thinking';
  useEffect(() => { list.current?.scrollTo?.({ top: list.current.scrollHeight }); }, [messages.length, last?.state]);

  function send() {
    if ((!text.trim() && !marked) || say.isPending || thinking) return;
    say.mutate({ agent, target, target_id: targetId, text: text.trim(), ...(marked ? { marks: marked.marks, picture: marked.picture, marked: marked.marked } : {}) }, { onSuccess: () => { setText(''); onMarked(null); } });
  }

  return (
    <aside className="st-chat" aria-label="Talk to an agent">
      <div className="st-chat__head">
        <Select aria-label="Agent" options={agents.map((role) => ({ value: role, label: NAMES[role]! }))} value={agent} onChange={(e) => setAgent(e.target.value as AgentRole)} />
        <IconButton icon="x" label="Close chat" onClick={onClose} />
      </div>
      <ul className="st-chat__list" ref={list} aria-live="polite">
        {thread.isError && <li><ErrorNote error={thread.error} onRetry={() => void thread.refetch()} /></li>}
        {thread.data?.length === 0 && <li className="muted">{HELLO[agent]} Nothing changes until you apply it.</li>}
        {messages.map((message) => <Bubble key={message.id} message={message} name={name} />)}
      </ul>
      <form className="st-chat__form" onSubmit={(event) => { event.preventDefault(); send(); }}>
        {say.isError && <ErrorNote error={say.error} title="Your comment was not sent" />}
        {marked && (
          <div className="st-chat__marked">
            <img src={marked.preview} alt="Marked picture to send" />
            <span className="muted">{marked.marks.length === 1 ? '1 mark' : `${marked.marks.length} marks`}</span>
            <IconButton icon="x" label="Remove the marked picture" onClick={() => onMarked(null)} />
          </div>
        )}
        <textarea
          className="az-input" rows={3} aria-label="Your comment" placeholder={`Tell ${name === 'Picture and camera' ? 'the agent' : `the ${name.toLowerCase()}`} what to change`} value={text}
          onChange={(event) => setText(event.target.value)}
          onKeyDown={(event) => { if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); send(); } }}
        />
        <div className="st-actions">
          <Button type="submit" size="sm" icon="send" disabled={(!text.trim() && !marked) || say.isPending || thinking}>Send</Button>
          <span className="muted">Shift+Enter for a new line</span>
        </div>
      </form>
    </aside>
  );
}
