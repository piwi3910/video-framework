import { useQueryClient } from '@tanstack/react-query';
import type { QueryClient } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { invalidationsFor } from './keys';
import type { Invalidation } from './keys';
import type { ChangeEvent } from './types';

export type LiveState = 'connecting' | 'live' | 'reconnecting';

/** Running jobs report progress often, so changes are collected and applied together. */
const BATCH_MS = 300;
const MAX_RETRY_MS = 15_000;

export function connectEvents(client: QueryClient, onState: (state: LiveState) => void): () => void {
  let source: EventSource | null = null;
  let retryTimer: ReturnType<typeof setTimeout> | undefined;
  let batchTimer: ReturnType<typeof setTimeout> | undefined;
  let failures = 0;
  let missedEvents = false;
  const pending = new Map<string, Invalidation>();

  function flush() {
    batchTimer = undefined;
    for (const entry of pending.values()) void client.invalidateQueries(entry);
    pending.clear();
  }

  function open() {
    source = new EventSource('/api/events');
    source.onopen = () => {
      failures = 0;
      onState('live');
      // Anything may have changed while the connection was down.
      if (missedEvents) void client.invalidateQueries();
      missedEvents = false;
    };
    source.onmessage = (message: MessageEvent<string>) => {
      let event: ChangeEvent;
      try {
        event = JSON.parse(message.data) as ChangeEvent;
      } catch {
        return;
      }
      for (const entry of invalidationsFor(event)) pending.set(JSON.stringify(entry), entry);
      batchTimer ??= setTimeout(flush, BATCH_MS);
    };
    source.onerror = () => {
      missedEvents = true;
      onState('reconnecting');
      // The browser retries a dropped connection itself, but gives up after an HTTP error.
      if (source?.readyState !== EventSource.CLOSED) return;
      source.close();
      clearTimeout(retryTimer);
      retryTimer = setTimeout(open, Math.min(1000 * 2 ** failures++, MAX_RETRY_MS));
    };
  }

  open();
  return () => {
    source?.close();
    clearTimeout(retryTimer);
    clearTimeout(batchTimer);
  };
}

export function useLiveUpdates(): LiveState {
  const client = useQueryClient();
  const [state, setState] = useState<LiveState>('connecting');
  useEffect(() => connectEvents(client, setState), [client]);
  return state;
}
