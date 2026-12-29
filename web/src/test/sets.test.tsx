import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, test } from 'vitest';
import { installMockApi, kitchenSet } from './mockApi';
import { renderApp } from './render';

test('a place can get a set, and other items cannot', async () => {
  const { sent } = installMockApi();
  renderApp('/projects/p1/library/house');
  const user = userEvent.setup();
  const section = await screen.findByRole('region', { name: 'Set' });
  await user.click(within(section).getByRole('button', { name: 'Build set' }));
  await user.type(screen.getByLabelText('Extra instructions'), 'Four metres wide');
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Build set' }));
  await waitFor(() => expect(sent('POST')).toMatchObject([{ path: '/api/items/house/set/build', body: { note: 'Four metres wide' } }]));
});

test('a character has no set', async () => {
  installMockApi();
  renderApp('/projects/p1/library/mara');
  await screen.findByRole('region', { name: 'Files' });
  expect(screen.queryByRole('region', { name: 'Set' })).toBeNull();
});

test('a set shows a still for each camera, and its code is checked before it is saved', async () => {
  const { db, sent } = installMockApi();
  db.versions.house!.at(-1)!.set = kitchenSet;
  renderApp('/projects/p1/library/house');
  expect(await screen.findByAltText('The set through the camera push in')).toBeTruthy();
  expect(screen.getByRole('img', { name: 'Plan of Lighthouse from above' })).toBeTruthy();

  const code = screen.getByLabelText<HTMLTextAreaElement>('JSON');
  expect(code.value).toContain('"at": [1.5, -1, 1.5]');
  const save = screen.getByRole<HTMLButtonElement>('button', { name: 'Check and save', hidden: true });
  fireEvent.change(code, { target: { value: '{"room": ' } });
  expect(screen.getByText(/This is not valid JSON/)).toBeTruthy();
  expect(save.disabled).toBe(true);
  fireEvent.change(code, { target: { value: JSON.stringify({ ...kitchenSet, cameras: [] }) } });
  fireEvent.click(save);
  expect(await screen.findByText('cameras must have 1 to 12 entries, not 0.')).toBeTruthy();
  fireEvent.change(code, { target: { value: '' } });
  fireEvent.click(save);
  await waitFor(() => expect(sent('PUT').at(-1)).toMatchObject({ path: '/api/items/house/set', body: { set: null } }));
});

test('a shot is staged only when its place has a set', async () => {
  const { db, sent } = installMockApi();
  db.versions.house![0]!.set = kitchenSet;
  db.shots[0]!.refs = [...db.shots[0]!.refs, { item_id: 'house', version_id: 'house_v1', item_name: 'Lighthouse', kind: 'place', version_number: 1, outdated: false }];
  renderApp('/projects/p1/shots/s1');
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Stage this shot' }));
  await user.selectOptions(screen.getByLabelText('Set camera'), 'push in');
  await user.click(screen.getByRole('button', { name: 'Place Mara' }));
  await user.selectOptions(screen.getByLabelText('Mark of Mara'), 'door');
  await user.selectOptions(screen.getByLabelText('Mara faces'), 'tall window');
  await user.click(screen.getByRole('button', { name: 'Preview' }));
  expect(await screen.findByAltText('Preview of the staging')).toBeTruthy();
  await user.click(screen.getByLabelText(/Guide with a moving clip/));
  await user.selectOptions(screen.getByLabelText('Mara walks to, stop 1'), 'at the sink');
  await user.click(screen.getByRole('button', { name: 'Save staging' }));
  await waitFor(() => expect(sent('PATCH')).toHaveLength(1));
  expect(sent('PATCH')[0]!.body.spec).toMatchObject({
    action: db.shots[0]!.spec.action, // the rest of the shot stays
    staging: { camera: 'push in', motion: true, actors: [{ item_id: 'mara', mark: 'door', facing: 'tall window', path: ['at the sink'] }] },
  });
});

test('an own camera needs three numbers for each point', async () => {
  const { db, sent } = installMockApi();
  db.versions.house![0]!.set = kitchenSet;
  db.shots[1]!.status = 'draft';
  renderApp('/projects/p1/shots/s2');
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Stage this shot' }));
  await user.selectOptions(screen.getByLabelText('Set camera'), 'Own camera');
  await user.clear(screen.getByLabelText('Position'));
  await user.type(screen.getByLabelText('Position'), '1, 2');
  await user.click(screen.getByRole('button', { name: 'Save staging' }));
  expect(await screen.findByText(/Position needs three numbers/)).toBeTruthy();
  expect(sent('PATCH')).toHaveLength(0);
  await user.type(screen.getByLabelText('Position'), ', 1.5');
  await user.click(screen.getByRole('button', { name: 'Save staging' }));
  await waitFor(() => expect(sent('PATCH')[0]!.body.spec.staging).toMatchObject({ camera: '', custom_camera: { at: [1, 2, 1.5], look_at: [2, 2, 1.1], lens: 28 } }));
});

test('a shot without a set has no staging', async () => {
  installMockApi();
  renderApp('/projects/p1/shots/s2');
  await screen.findByRole('region', { name: 'Shot description' });
  expect(screen.queryByRole('region', { name: 'Staging' })).toBeNull();
});
