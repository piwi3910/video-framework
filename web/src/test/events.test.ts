import { QueryClient } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { connectEvents } from '../api/events';
import { keys } from '../api/keys';
import type { ChangeEvent } from '../api/types';
import { FakeEventSource } from './setup';

let client: QueryClient;
let states: string[];
let disconnect: () => void;
const jobs = keys.jobs({ limit: 100 });
const all = {
  projects: keys.projects, project: keys.project('p1'), items: keys.items('p1'), otherItems: keys.items('p2'), episodes: keys.episodes('p1'), projectAgents: keys.projectAgents('p1'),
  item: keys.item('i1'), versions: keys.itemVersions('i1'), exports: keys.exports('e1'), scenes: keys.scenes('e1'), shots: keys.shots('sc1'), shot: keys.shot('s1'), takes: keys.takes('s1'),
  jobs, job: keys.job('j1'), queue: keys.queue, pools: keys.pools, models: keys.models, agents: keys.agents,
} as const;

beforeEach(() => {
  vi.useFakeTimers();
  client = new QueryClient();
  states = [];
  disconnect = connectEvents(client, (state) => states.push(state));
  FakeEventSource.last!.onopen!();
  for (const key of Object.values(all)) client.setQueryData(key, []);
});
afterEach(() => { disconnect(); vi.useRealTimers(); });

const stale = () => Object.entries(all).filter(([, key]) => client.getQueryState(key)?.isInvalidated).map(([name]) => name).sort();
const send = (event: Partial<ChangeEvent>) => FakeEventSource.last!.onmessage!({ data: JSON.stringify({ project_id: 'p1', ...event }) });

test.each<[ChangeEvent['type'], string, string[]]>([
  ['project', 'p1', ['project', 'projects']],
  ['item', 'i1', ['item', 'items', 'shot', 'shots', 'takes', 'versions']],
  ['episode', 'e1', ['episodes']],
  ['scene', 'sc1', ['exports', 'scenes', 'shots']],
  ['shot', 's1', ['exports', 'items', 'shot', 'shots', 'takes']],
  ['take', 't1', ['exports', 'shot', 'shots', 'takes']],
  ['export', 'x1', ['exports']],
  ['job', 'j1', ['job', 'jobs', 'queue']],
  ['queue', '', ['pools', 'queue']],
  ['model', 'm1', ['models', 'pools', 'queue']],
  ['agent', 'writer', ['projectAgents']],
])('a %s event refetches what it changed', (type, id, expected) => {
  send({ type, id });
  vi.advanceTimersByTime(1000);
  expect(stale()).toEqual(expected);
});

test('a studio-wide agent change refetches the studio agents', () => {
  send({ type: 'agent', id: 'writer', project_id: null });
  vi.advanceTimersByTime(1000);
  expect(stale()).toEqual(['agents']);
});

test('collects many progress events into one refetch', () => {
  const invalidate = vi.spyOn(client, 'invalidateQueries');
  for (let i = 0; i < 50; i++) send({ type: 'job', id: 'j1' });
  vi.advanceTimersByTime(1000);
  expect(invalidate).toHaveBeenCalledTimes(2); // jobs and queue
});

test('ignores broken messages and unknown types', () => {
  FakeEventSource.last!.onmessage!({ data: 'not json' });
  send({ type: 'other' as ChangeEvent['type'], id: 'x' });
  vi.advanceTimersByTime(1000);
  expect(stale()).toEqual([]);
});

test('connects again after the server closed the stream, and refetches everything', () => {
  const first = FakeEventSource.last!;
  first.readyState = FakeEventSource.CLOSED;
  first.onerror!();
  expect(states.at(-1)).toBe('reconnecting');
  vi.advanceTimersByTime(1000);
  expect(FakeEventSource.last).not.toBe(first);
  expect(stale()).toEqual([]);
  FakeEventSource.last!.onopen!();
  expect(states.at(-1)).toBe('live');
  expect(stale()).toEqual(Object.keys(all).sort());
});

test('leaves a dropped connection to the browser, then refetches', () => {
  const first = FakeEventSource.last!;
  first.readyState = 0;
  first.onerror!();
  vi.advanceTimersByTime(60_000);
  expect(FakeEventSource.last).toBe(first);
  first.onopen!();
  expect(stale()).toEqual(Object.keys(all).sort());
});
