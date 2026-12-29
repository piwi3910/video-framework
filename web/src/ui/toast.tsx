import { useSyncExternalStore } from 'react';
import { Toast, ToastStack } from '../azrty';

interface Entry { id: number; tone: 'good' | 'bad'; title: string; body?: string }

let entries: Entry[] = [];
let nextId = 1;
const listeners = new Set<() => void>();

function set(next: Entry[]) {
  entries = next;
  for (const listener of listeners) listener();
}
export function dismiss(id: number) {
  set(entries.filter((entry) => entry.id !== id));
}
export function notify(tone: Entry['tone'], title: string, body?: string) {
  const entry = { id: nextId++, tone, title, ...(body ? { body } : {}) };
  // The same message twice is one problem, not two.
  set([...entries.filter((e) => e.title !== title || e.body !== body), entry].slice(-4));
  // Errors stay until dismissed.
  if (tone === 'good') setTimeout(() => dismiss(entry.id), 5000);
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

export function Toasts() {
  const list = useSyncExternalStore(subscribe, () => entries);
  return (
    <ToastStack>
      {list.map((entry) => (
        <Toast key={entry.id} tone={entry.tone} title={entry.title} onClose={() => dismiss(entry.id)}>
          {entry.body}
        </Toast>
      ))}
    </ToastStack>
  );
}
