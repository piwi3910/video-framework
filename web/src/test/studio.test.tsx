import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, test } from 'vitest';
import { installMockApi } from './mockApi';
import { renderApp } from './render';

test('a camera move fills in wording that works, and keeps the framing that was there', async () => {
  const { sent } = installMockApi();
  renderApp('/projects/p1/shots/s1');
  const user = userEvent.setup();
  const move = await screen.findByLabelText('Camera move or effect');
  const framing = (screen.getByLabelText('Framing') as HTMLInputElement).value;
  await user.selectOptions(move, 'Push in');
  expect((screen.getByLabelText('Camera') as HTMLInputElement).value).toBe("The camera pushes in toward the person's face");
  await user.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(sent('PATCH')[0]?.body.spec).toMatchObject({ camera: "The camera pushes in toward the person's face", framing }));
});

test('one camera position becomes two cuts without losing what was written', async () => {
  const { sent } = installMockApi();
  renderApp('/projects/p1/shots/s1');
  const user = userEvent.setup();
  const action = (await screen.findByLabelText('Action') as HTMLTextAreaElement).value;
  await user.click(screen.getByRole('button', { name: 'Add cut' }));
  expect((screen.getByLabelText('Action of cut 1') as HTMLTextAreaElement).value).toBe(action);
  await user.type(screen.getByLabelText('Action of cut 2'), 'Her hand closes around the letter');
  await user.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(sent('PATCH')[0]?.body.spec.cuts).toMatchObject([{ action }, { action: 'Her hand closes around the letter', seconds: 3 }]));
});

test('an idea is sent to the planner', async () => {
  const mock = installMockApi();
  mock.db.scenes = [];
  renderApp('/projects/p1/episodes/e1');
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Plan from an idea' }));
  await user.type(screen.getByLabelText(/^Idea/), 'A witch and a dying candle');
  await user.click(screen.getByRole('button', { name: 'Plan episode' }));
  await waitFor(() => expect(mock.sent('POST')).toMatchObject([{ path: '/api/episodes/e1/plan', body: { idea: 'A witch and a dying candle', seconds: 60 } }]));
});

test('a character gets the missing views of a sheet', async () => {
  const { sent } = installMockApi();
  renderApp('/projects/p1/library/mara');
  await userEvent.setup().click(await screen.findByRole('button', { name: 'Make sheet' }));
  await waitFor(() => expect(sent('POST')).toMatchObject([{ path: '/api/items/mara/sheet' }]));
});

test('a finished posting kit shows its texts and asks for the AI label', async () => {
  const mock = installMockApi();
  mock.db.posting = { job: null, posting: { episode_id: 'e1', titles: ['Who lit it?', 'Ten years', 'He knows'], description: 'He came back.', tiktok: 'He knows.', instagram: 'Look.', hashtags: ['#shortdrama'], cover_text: 'He knows', cover: null, titled: null, created_at: new Date().toISOString() } };
  renderApp('/projects/p1/episodes/e1');
  expect(await screen.findByText('Who lit it?')).toBeTruthy();
  expect(screen.getByText('He knows. #shortdrama')).toBeTruthy();
  expect(screen.getByText('Say that it is made with AI')).toBeTruthy();
  await userEvent.setup().click(screen.getByRole('button', { name: 'Make a new one' }));
  await waitFor(() => expect(mock.sent('POST')).toMatchObject([{ path: '/api/episodes/e1/posting' }]));
});

test('the queue shows a card that is out of use, and the last backup', async () => {
  const mock = installMockApi();
  mock.db.pools[0]!.problem = 'the graphics card stopped answering';
  renderApp('/queue');
  const user = userEvent.setup();
  expect(await screen.findByText(/the graphics card stopped answering/)).toBeTruthy();
  expect(await screen.findByText(/147 files/)).toBeTruthy();
  await user.click(screen.getByRole('button', { name: 'Use it again' }));
  await waitFor(() => expect(mock.sent('PATCH')).toMatchObject([{ path: '/api/pools/pool1', body: { problem: '' } }]));
});

test('finishing an episode says what was repaired and what is still wrong', async () => {
  const mock = installMockApi();
  const now = new Date().toISOString();
  const note = { shot_id: 's1', shot: 'The scar', at: now };
  mock.db.finish = { finish: { episode_id: 'e1', status: 'done', step: 'Done, with 1 things that need your eyes', replace_approved: false, export_id: 'x1', started_at: now, updated_at: now,
    fixed: [{ ...note, found: 'It is much brighter than the next shot.', did: 'It was reworded' }], open: [{ ...note, found: 'The flame stays yellow.', did: 'Every try is used up' }] } };
  renderApp('/projects/p1/episodes/e1');
  const user = userEvent.setup();
  expect(await screen.findByText('The flame stays yellow.')).toBeTruthy();
  expect(screen.getByText('It is much brighter than the next shot.')).toBeTruthy();
  await user.click(screen.getByRole('button', { name: 'Check and finish again' }));
  await user.click(screen.getByRole('checkbox', { name: /Also make shots again/ }));
  await user.click(screen.getByRole('button', { name: 'Finish episode' }));
  await waitFor(() => expect(mock.sent('POST')).toMatchObject([{ path: '/api/episodes/e1/finish', body: { replace_approved: true } }]));
});
