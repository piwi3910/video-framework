import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, test } from 'vitest';
import { installMockApi } from './mockApi';
import { renderApp } from './render';

const optionsOf = (select: HTMLElement) => within(select).getAllByRole('option').map((option) => option.textContent);

test('an agent is only offered enabled models with the capability it needs', async () => {
  const { sent } = installMockApi();
  renderApp('/agents');
  const user = userEvent.setup();
  await screen.findByText('Turns a brief into shots.');
  const [writer, renderer, reviewer] = screen.getAllByLabelText('Model');
  expect(optionsOf(writer!)).toEqual(['No model', 'Qwen3-32B', 'Qwen-VL-32B']);
  expect(optionsOf(renderer!)).toEqual(['No model', 'MiniMax-H3-video']);
  expect(optionsOf(reviewer!)).toEqual(['No model', 'Qwen-VL-32B']);

  await user.selectOptions(writer!, 'm3');
  await user.click(screen.getByRole('button', { name: 'Save Writer' }));
  await waitFor(() => expect(sent('PATCH')).toMatchObject([{ path: '/api/agents/writer', body: { model_id: 'm3' } }]));
  expect(sent('PATCH')[0]!.body).not.toHaveProperty('instructions');
});

test('an agent keeps showing a chosen model that no longer fits, and says so', async () => {
  const mock = installMockApi();
  mock.db.agents[0]!.model_id = 'm4';
  renderApp('/agents');
  expect(await screen.findByText(/Old writer is turned off or cannot do text/)).toBeTruthy();
  expect((screen.getAllByLabelText('Model')[0] as HTMLSelectElement).value).toBe('m4');
});

test('a project override is sent whole, with null for inherited fields', async () => {
  const { sent } = installMockApi();
  renderApp('/projects/p1/agents');
  const user = userEvent.setup();
  const [writer] = await screen.findAllByLabelText('Model');
  expect(optionsOf(writer!)[0]).toBe('Studio setting (Qwen3-32B)');
  await user.selectOptions(writer!, 'm3');
  await user.click(screen.getByRole('button', { name: 'Save Writer' }));
  await waitFor(() => expect(sent('PUT')).toMatchObject([{ path: '/api/projects/p1/agents/writer', body: { model_id: 'm3', instructions: null } }]));
});

test('editing an approved item says that it starts a draft, and does', async () => {
  const { sent } = installMockApi();
  renderApp('/projects/p1/library/mara');
  const user = userEvent.setup();
  expect(await screen.findByText('Version 2 is approved and locked')).toBeTruthy();
  expect(screen.queryByRole('button', { name: 'Approve version' })).toBeNull();

  await user.type(screen.getByLabelText('Description'), ' She wears glasses.');
  await user.click(screen.getByRole('button', { name: 'Start draft 3' }));
  expect(await screen.findByText('Version 3 is a draft')).toBeTruthy();
  expect(screen.getByText(/Shots keep using version 2 until you approve this draft/)).toBeTruthy();
  expect(Object.keys(sent('PATCH')[0]!.body)).toEqual(['description']);
});

test('approving asks first, then locks the version', async () => {
  const { sent } = installMockApi();
  renderApp('/projects/p1/library/house');
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Approve version' }));
  expect(sent('POST')).toHaveLength(0);
  const dialog = screen.getByRole('dialog');
  expect(dialog.textContent).toContain('This locks the description, rules and files of version 2');
  await user.click(within(dialog).getByRole('button', { name: 'Approve version' }));
  expect(await screen.findByText('Version 2 is approved and locked')).toBeTruthy();
  expect(screen.queryByRole('dialog')).toBeNull();
});

test('an item cannot be approved without a description or with unsaved edits', async () => {
  installMockApi();
  renderApp('/projects/p1/library/kitchen');
  const user = userEvent.setup();
  expect(await screen.findByText('Add a description before approving')).toBeTruthy();
  const approve = screen.getByRole<HTMLButtonElement>('button', { name: 'Approve version' });
  expect(approve.disabled).toBe(true);
  await user.type(screen.getByLabelText('Description'), 'A small kitchen.');
  expect(await screen.findByText('Save your changes before approving')).toBeTruthy();
  await user.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(approve.disabled).toBe(false));
});

test('leaving with unsaved edits asks first', async () => {
  installMockApi();
  const router = renderApp('/projects/p1/library/kitchen');
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText('Description'), 'x');
  await user.click(screen.getByRole('link', { name: 'Queue' }));
  const dialog = await screen.findByRole('dialog', { name: 'Discard your changes' });
  expect(router.state.location.pathname).toBe('/projects/p1/library/kitchen');
  await user.click(within(dialog).getByRole('button', { name: 'Discard changes' }));
  await waitFor(() => expect(router.state.location.pathname).toBe('/queue'));
});

test('a shot shows each take with its findings, failures first', async () => {
  installMockApi();
  renderApp('/projects/p1/shots/s1');
  const take = await screen.findByRole('listitem', { name: 'Take 2' });
  const findings = within(take).getAllByRole('listitem').map((entry) => entry.textContent);
  expect(findings).toEqual([
    'Failoutfit_colourThe coat is blue. The library says it is red.Found by rule_checker',
    'Warningcamera_staticThe camera hardly moves. The shot asks for a slow push in.Found by reviewer',
  ]);
  expect(within(take).getByText('Named the coat colour first in the prompt')).toBeTruthy();
  expect(within(screen.getByRole('listitem', { name: 'Take 1' })).getByText('Nothing, this is the first take.')).toBeTruthy();
});

test('rejecting a take needs a reason', async () => {
  const { sent } = installMockApi();
  renderApp('/projects/p1/shots/s1');
  const user = userEvent.setup();
  await user.click(within(await screen.findByRole('listitem', { name: 'Take 2' })).getByRole('button', { name: 'Reject take' }));
  const dialog = screen.getByRole('dialog');
  const submit = within(dialog).getByRole<HTMLButtonElement>('button', { name: 'Reject take' });
  expect(submit.disabled).toBe(true);
  await user.type(within(dialog).getByLabelText('Reason'), 'Coat is blue');
  await user.click(submit);
  await waitFor(() => expect(sent('POST')).toMatchObject([{ path: '/api/takes/t2/reject', body: { reason: 'Coat is blue' } }]));
});

test('the item picker offers approved items and explains the others', async () => {
  installMockApi();
  renderApp('/projects/p1/shots/s1');
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Choose items' }));
  const dialog = await screen.findByRole('dialog');
  await within(dialog).findByText('Not available: no approved version');
  expect(within(dialog).getAllByRole('checkbox')).toHaveLength(4);
  expect(within(dialog).queryByRole('checkbox', { name: /Green ring/ })).toBeNull();
  expect(within(dialog).getByRole('link', { name: 'Green ring' })).toBeTruthy();
});

test('running a shot can be scheduled, and choosing a time does not submit the form', async () => {
  const { sent } = installMockApi();
  renderApp('/projects/p1/shots/s3');
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Run shot' }));
  await user.click(screen.getByRole('radio', { name: 'At a set time' }));
  expect(sent('POST')).toHaveLength(0);
  await user.type(screen.getByLabelText('Not before'), '2099-01-02T03:04');
  await user.type(screen.getByLabelText('Priority'), '5');
  await user.click(screen.getByRole('button', { name: 'Schedule' }));
  await waitFor(() => expect(sent('POST')).toMatchObject([{ path: '/api/shots/s3/run', body: { priority: 5, run_after: new Date('2099-01-02T03:04').toISOString() } }]));
});

test('the queue shows job errors in the drawer and cancels only after a confirm', async () => {
  const { sent } = installMockApi();
  renderApp('/queue');
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Front picture of Green ring' }));
  expect(await screen.findByText('ComfyUI answered 500: out of memory while loading the model')).toBeTruthy();
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  await user.click(screen.getByRole('button', { name: 'Cancel: Render take 1 of shot 2' }));
  expect(screen.getByRole('dialog').textContent).toContain('Jobs that depend on it are cancelled too');
  expect(sent('POST')).toHaveLength(0);
});

test('a load error shows the API message with a way to try again', async () => {
  installMockApi();
  renderApp('/projects/p1/shots/nope');
  expect((await screen.findAllByText('There is no shot with this id.')).length).toBeGreaterThan(0);
  expect(screen.getAllByRole('button', { name: 'Try again' }).length).toBeGreaterThan(0);
});

test('a take shows plain labels for findings and the measured numbers', async () => {
  const { db } = installMockApi();
  db.takes[0]!.findings = [{ code: 'F-WORDS', severity: 'fail', detail: 'Heard "He knew." Expected "He knew. All this time."', source: 'checker' }];
  db.jobs.push({
    ...db.jobs.at(-1)!, id: 'j9', shot_id: 's1', take_id: 't2', item_id: null, type: 'check', agent: 'checker', status: 'succeeded', error: '',
    output: {
      measured: {
        frames: 124, seconds: 5.17, faces_most: 1, people: [{ name: 'Mara', face_median: 0.746, face_worst: 0.71, frames_seen: 21 }],
        heard: 'He knew.', speech_ends: 4.5, voices: [{ name: 'Mara', line: null, score: 0.53, seconds: 1.6 }], longest_freeze: 0, hard_cuts: 0,
      },
      findings: [],
    },
  });
  renderApp('/projects/p1/shots/s1');
  const take = await screen.findByRole('listitem', { name: 'Take 2' });
  expect(within(take).getByText('Spoken words').getAttribute('title')).toBe('F-WORDS');
  await within(take).findByText('Measurements');
  expect(within(take).getByText('Face of Mara').nextElementSibling!.textContent).toBe('0.75, lowest 0.71');
  expect(within(take).getByText('Voice of Mara').nextElementSibling!.textContent).toBe('0.53');
  expect(within(screen.getByRole('listitem', { name: 'Take 1' })).queryByText('Measurements')).toBeNull();
});

test('the checker is offered measuring models and has no instructions', async () => {
  const { db } = installMockApi();
  db.agents.push({ role: 'checker', name: 'Checker', description: 'Measures takes.', needs: 'measure', model_id: null, instructions: '', max_attempts: 2 });
  db.models.push({ ...db.models[0]!, id: 'm9', name: 'Checks', adapter: 'checks', capabilities: ['measure'] });
  renderApp('/agents');
  await screen.findByText('Measures takes.');
  expect(optionsOf(screen.getAllByLabelText('Model').at(-1)!)).toEqual(['No model', 'Checks']);
  expect(screen.getAllByLabelText('Instructions')).toHaveLength(db.agents.length - 1);
});
