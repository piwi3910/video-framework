import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, test } from 'vitest';
import { toMark } from '../ui/annotate';
import { placeOf } from '../ui/chat';
import { installMockApi } from './mockApi';
import { renderApp } from './render';

test('a comment gets a proposal, and nothing changes until it is applied', async () => {
  const { sent } = installMockApi();
  renderApp('/projects/p1/episodes/e1');
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Talk to an agent' })); // closed at first on a narrow window
  const chat = await screen.findByRole('complementary', { name: 'Talk to an agent' });
  await within(chat).findByText(/Nothing changes until you apply it/);
  await user.type(within(chat).getByLabelText('Your comment'), 'Go closer{Enter}');
  expect(await within(chat).findByText('Moving closer shows her face.')).toBeTruthy();
  expect(within(chat).getByText('Medium close-up').tagName).toBe('DEL');
  expect((sent('POST')[0]!.body as FormData).get('agent')).toBe('writer');
  expect(sent('POST')).toHaveLength(1);

  await user.click(within(chat).getByRole('button', { name: 'Apply and draft' }));
  await waitFor(() => expect(sent('POST')[1]).toMatchObject({ path: '/api/messages/c1/apply', body: { quality: 'draft' } }));
  expect(await within(chat).findByText('Applied')).toBeTruthy();
});

test('the panel follows the page', async () => {
  installMockApi();
  renderApp('/projects/p1/shots/s1');
  await userEvent.click(await screen.findByRole('button', { name: 'Talk to an agent' }));
  const chat = await screen.findByRole('complementary', { name: 'Talk to an agent' });
  expect(within(within(chat).getByLabelText('Agent')).getAllByRole('option').map((o) => o.textContent)).toEqual(['Picture and camera', 'Writer', 'Reviewer', 'Repair']);
  expect(placeOf('/projects/p1/library/mara')).toEqual({ projectId: 'p1', target: 'item', targetId: 'mara' });
  expect(placeOf('/projects/p1/episodes')).toBeNull();
  expect(placeOf('/queue')).toBeNull();
});

test('a mark is a box in thousandths, whichever way it was drawn', () => {
  expect(toMark({ shape: 'circle', points: [[0.5, 0.8], [0.25, 0.4]] })).toEqual({ shape: 'circle', box: [250, 400, 500, 800] });
});
