import { cleanup } from '@testing-library/react';
import { afterEach, vi } from 'vitest';

// jsdom has no EventSource. Tests that need events drive this one by hand.
export class FakeEventSource {
  static readonly CLOSED = 2;
  static last: FakeEventSource | null = null;
  readyState = 1;
  onopen: (() => void) | null = null;
  onmessage: ((message: { data: string }) => void) | null = null;
  onerror: (() => void) | null = null;
  readonly url: string;
  constructor(url: string) {
    this.url = url;
    FakeEventSource.last = this;
  }
  close() { this.readyState = FakeEventSource.CLOSED; }
}
vi.stubGlobal('EventSource', FakeEventSource);
window.scrollTo = () => {};

afterEach(cleanup);
