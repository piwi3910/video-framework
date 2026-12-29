import { expect, test, vi } from 'vitest';
import { api, ApiRequestError } from '../api/client';

function answer(status: number, body: string | null) {
  globalThis.fetch = vi.fn(async () => new Response(body, { status }));
}
const caught = async (promise: Promise<unknown>) => {
  const error = await promise.then(() => null, (reason: unknown) => reason);
  expect(error).toBeInstanceOf(ApiRequestError);
  return error as ApiRequestError;
};

test('passes on the message and code of an API error unchanged', async () => {
  answer(409, '{"error":{"code":"working","message":"Shot 3 is working."}}');
  expect(await caught(api.runShot('s3', {}))).toMatchObject({ status: 409, code: 'working', message: 'Shot 3 is working.' });
});

test('explains an error answer that is not an ApiError', async () => {
  answer(502, '<html>Bad gateway</html>');
  const error = await caught(api.projects());
  expect(error.status).toBe(502);
  expect(error.message).toContain('status 502');
  answer(500, '{"error":"boom"}');
  expect((await caught(api.projects())).message).toContain('status 500');
});

test('explains a server that does not answer', async () => {
  globalThis.fetch = vi.fn(async () => { throw new TypeError('Failed to fetch'); });
  expect(await caught(api.projects())).toMatchObject({ code: 'network', status: 0 });
});

test('rejects a 200 answer that is not JSON', async () => {
  answer(200, '<!doctype html>');
  expect((await caught(api.projects())).code).toBe('bad_response');
});

test('accepts 204, and sends only the filters that are set', async () => {
  answer(204, null);
  await expect(api.deletePool('x')).resolves.toBeUndefined();
  answer(200, '[]');
  await api.jobs({ status: 'failed', limit: 10 });
  expect(fetch).toHaveBeenCalledWith('/api/jobs?status=failed&limit=10', expect.anything());
});

test('uploads a file as a form, and lets the browser set the content type', async () => {
  answer(200, '{}');
  await api.uploadFile('i1', 'front', new File(['x'], 'front.png'));
  const init = vi.mocked(fetch).mock.calls[0]![1]!;
  expect((init.body as FormData).get('role')).toBe('front');
  expect((init.body as FormData).get('file')).toBeInstanceOf(File);
  expect(init.headers).not.toHaveProperty('Content-Type');
});
