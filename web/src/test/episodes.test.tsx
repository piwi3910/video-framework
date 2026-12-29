import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, test } from 'vitest';
import { exported, installMockApi, song } from './mockApi';
import { renderApp } from './render';

const EPISODE = '/projects/p1/episodes/e1';
const exportSection = () => screen.findByRole('region', { name: 'Export' });

async function chooseDelete(user: ReturnType<typeof userEvent.setup>, of: string, action: string) {
  await user.click(await screen.findByRole('button', { name: `More actions for ${of}` }));
  await user.click(screen.getByRole('menuitem', { name: action }));
  return screen.findByRole('dialog', { name: action });
}

test('exporting explains what is not approved, and can include it', async () => {
  const { sent } = installMockApi();
  renderApp(EPISODE);
  const user = userEvent.setup();
  await user.click(await within(await exportSection()).findByRole('button', { name: 'Export episode' }));
  const dialog = screen.getByRole('dialog');
  await user.click(within(dialog).getByRole('button', { name: 'Export episode' }));
  expect(await within(dialog).findByText(/Not approved: "The letter"/)).toBeTruthy();
  await user.click(within(dialog).getByRole('checkbox', { name: /Include unapproved shots/ }));
  await user.click(within(dialog).getByRole('button', { name: 'Export episode' }));
  // The running export shows its progress, and a second one can't be started by accident.
  const section = await exportSection();
  expect(await within(section).findByText('37%')).toBeTruthy();
  expect(within(section).getByRole<HTMLButtonElement>('button', { name: 'Exporting' }).disabled).toBe(true);
  expect(sent('POST').map((call) => call.body.include_unapproved)).toEqual([false, true]);
});

test('shows the newest finished export with what is missing, and older ones to download', async () => {
  const { db } = installMockApi();
  db.exports = [exported(3, { outdated: true, missing: ['The light goes on'] }), exported(2, { status: 'error', media: null, error: 'Cancelled by you.' }), exported(1)];
  renderApp(EPISODE);
  const section = await exportSection();
  expect((await within(section).findByLabelText('Export 3')).getAttribute('src')).toBe('/api/files/export3');
  const link = within(section).getByRole('link', { name: 'Download export 3' });
  expect([link.getAttribute('href'), link.getAttribute('download')]).toEqual(['/api/files/export3', '1-the-letter-v3.mp4']);
  expect(within(section).getByRole('link', { name: 'Download the captions of export 3' }).getAttribute('download')).toBe('1-the-letter-v3.srt');
  expect(within(section).getByText('This export is outdated')).toBeTruthy();
  expect(within(section).getByText('1 shot left out')).toBeTruthy();
  expect(within(section).getByText(/The light goes on/)).toBeTruthy();
  expect(within(section).getByText('1 min 7 s')).toBeTruthy();
  expect(within(section).getByText('2 older exports')).toBeTruthy();
  expect(within(section).getByText(/Cancelled by you/)).toBeTruthy();
  expect(within(section).getByRole('link', { name: 'Download export 1' })).toBeTruthy();
});

test('a new export keeps the last finished one in view', async () => {
  const { db } = installMockApi();
  db.exports = [exported(2, { status: 'working', media: null, job_id: 'j5' }), exported(1)];
  renderApp(EPISODE);
  const section = await exportSection();
  expect(await within(section).findByText('42%')).toBeTruthy();
  expect(within(section).getByLabelText('Export 1')).toBeTruthy();
});

test('captions and music are on, and can be switched off', async () => {
  const { db, sent } = installMockApi();
  renderApp(EPISODE);
  const user = userEvent.setup();
  const open = async () => {
    await user.click(await within(await exportSection()).findByRole('button', { name: 'Export episode' }));
    return screen.getByRole('dialog');
  };
  let dialog = await open();
  expect(within(dialog).getByRole<HTMLInputElement>('checkbox', { name: /Music/ }).disabled).toBe(true);
  expect(within(dialog).getByRole<HTMLInputElement>('checkbox', { name: /Captions/ }).checked).toBe(true);
  await user.click(within(dialog).getByRole('button', { name: 'Export episode' }));
  await within(dialog).findByText(/Not approved/);
  await user.click(within(dialog).getByRole('button', { name: 'Cancel' }));
  db.music = [song(1, { chosen: true })];
  await user.click(within(await screen.findByRole('region', { name: 'Music' })).getByRole('button', { name: 'Compose' }));
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Compose' })); // refetches the tracks
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  dialog = await open();
  const music = within(dialog).getByRole<HTMLInputElement>('checkbox', { name: /Music/ });
  expect(music.checked).toBe(true);
  await user.click(music);
  await user.click(within(dialog).getByRole('checkbox', { name: /Captions/ }));
  await user.click(within(dialog).getByRole('button', { name: 'Export episode' }));
  await within(dialog).findByText(/Not approved/);
  expect(sent('POST').filter((call) => call.path.endsWith('/exports')).map((call) => call.body)).toEqual([{ include_unapproved: false, captions: true }, { include_unapproved: false, captions: false, music: false }]);
});

test('composing shows the jobs, and finished tracks can be played, used and deleted', async () => {
  const { db, sent } = installMockApi();
  db.music = [song(2), song(1, { chosen: true })];
  renderApp(EPISODE);
  const user = userEvent.setup();
  const section = await screen.findByRole('region', { name: 'Music' });
  expect((await within(section).findByLabelText('Play track 2')).getAttribute('src')).toBe('/api/files/song2');
  const first = within(section).getByRole('listitem', { name: 'Track 1' });
  expect(within(first).getByText('Used in exports')).toBeTruthy();
  await user.click(within(section).getByRole('button', { name: 'Use track 2' }));
  expect(await within(section).findByRole('button', { name: 'Use track 1' })).toBeTruthy();
  const dialog = await chooseDelete(user, 'track 1', 'Delete track');
  await user.click(within(dialog).getByRole('button', { name: 'Delete track' }));
  await waitFor(() => expect(within(section).queryByRole('listitem', { name: 'Track 1' })).toBeNull());
  await user.click(within(section).getByRole('button', { name: 'Compose' }));
  await user.type(screen.getByLabelText('Brief'), 'Only a cello');
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Compose' }));
  expect(await within(section).findByText('Plan music')).toBeTruthy();
  expect(within(section).getByText('Make music')).toBeTruthy();
  expect(sent('POST').map((call) => [call.path, call.body])).toEqual([['/api/music/m2/choose', {}], ['/api/episodes/e1/music', { brief: 'Only a cello' }]]);
});

test('deleting a scene asks first', async () => {
  const { sent } = installMockApi();
  renderApp(EPISODE);
  const user = userEvent.setup();
  const dialog = await chooseDelete(user, 'scene 2', 'Delete scene');
  expect(sent('DELETE')).toHaveLength(0);
  await user.click(within(dialog).getByRole('button', { name: 'Delete scene' }));
  await waitFor(() => expect(screen.queryByRole('region', { name: 'Scene 2: The cliff path' })).toBeNull());
  expect(sent('DELETE')).toMatchObject([{ path: '/api/scenes/sc2' }]);
});

test('deleting a shot returns to its episode, even with unsaved edits', async () => {
  installMockApi();
  const router = renderApp('/projects/p1/shots/s3');
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText('Action'), 'x');
  const dialog = await chooseDelete(user, 'this shot', 'Delete shot');
  await user.click(within(dialog).getByRole('button', { name: 'Delete shot' }));
  await waitFor(() => expect(router.state.location.pathname).toBe(EPISODE));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});

test('a take has its own delete action', async () => {
  const { sent } = installMockApi();
  renderApp('/projects/p1/shots/s1');
  const user = userEvent.setup();
  const dialog = await chooseDelete(user, 'take 1', 'Delete take');
  await user.click(within(dialog).getByRole('button', { name: 'Delete take' }));
  await waitFor(() => expect(screen.queryByRole('listitem', { name: 'Take 1' })).toBeNull());
  expect(sent('DELETE')).toMatchObject([{ path: '/api/takes/t1' }]);
});

test('an item in use stays, and the dialog says why', async () => {
  installMockApi();
  const router = renderApp('/projects/p1/library/mara');
  const user = userEvent.setup();
  const dialog = await chooseDelete(user, 'Mara', 'Delete item');
  await user.click(within(dialog).getByRole('button', { name: 'Delete item' }));
  expect(await within(dialog).findByText(/pinned in The letter/)).toBeTruthy();
  expect(router.state.location.pathname).toBe('/projects/p1/library/mara');
});

test('deleting a project needs its short name', async () => {
  const { sent } = installMockApi();
  const router = renderApp('/projects/p1');
  const user = userEvent.setup();
  const dialog = await chooseDelete(user, 'this project', 'Delete project');
  const submit = within(dialog).getByRole<HTMLButtonElement>('button', { name: 'Delete project' });
  expect(submit.disabled).toBe(true);
  await user.type(within(dialog).getByLabelText('Type the-last-light to confirm'), 'the-last-light');
  await user.click(submit);
  await waitFor(() => expect(router.state.location.pathname).toBe('/projects'));
  expect(sent('DELETE')).toMatchObject([{ path: '/api/projects/p1?confirm=the-last-light' }]);
});
