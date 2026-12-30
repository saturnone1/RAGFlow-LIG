import { act, renderHook, waitFor } from '@testing-library/react';

const mockGet = jest.fn();
const mockSave = jest.fn();
let mockIdentity = 'Bearer public-alice-session';
jest.mock('@/services/document-password-service', () => ({
  getDocumentPasswordStatus: (...args: unknown[]) => mockGet(...args),
  saveDocumentPassword: (...args: unknown[]) => mockSave(...args),
}));
jest.mock('@/utils/authorization-util', () => ({
  getAuthorization: () => mockIdentity,
}));

import { useDocumentPassword } from './use-document-password';

function deferredBoolean() {
  let resolve!: (value: boolean) => void;
  const promise = new Promise<boolean>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

beforeEach(() => {
  mockIdentity = 'Bearer public-alice-session';
  mockGet.mockReset().mockResolvedValue(false);
  mockSave.mockReset().mockResolvedValue(true);
});

it('sends the captured identity and an abort signal without changing password whitespace', async () => {
  const { result } = renderHook(() => useDocumentPassword('document'));
  await waitFor(() => expect(result.current.loading).toBe(false));
  let saved = false;
  await act(async () => {
    saved = await result.current.save({ password: '  한글 암호  ' });
  });
  expect(saved).toBe(true);
  expect(result.current.configured).toBe(true);
  expect(mockSave).toHaveBeenCalledWith(
    'document',
    { password: '  한글 암호  ' },
    expect.any(AbortSignal),
    'Bearer public-alice-session',
  );
});

it('ignores late status from a previous account', async () => {
  const old = deferredBoolean();
  mockGet.mockReturnValueOnce(old.promise);
  const { result, rerender } = renderHook(() =>
    useDocumentPassword('document'),
  );
  const signal = mockGet.mock.calls[0][1];
  mockIdentity = 'Bearer public-bob-session';
  rerender();
  await waitFor(() => expect(result.current.loading).toBe(false));
  await act(async () => {
    old.resolve(true);
    await old.promise;
  });
  expect(signal.aborted).toBe(true);
  expect(result.current.configured).toBe(false);
});

it('does not report a late save as successful after account replacement', async () => {
  const pending = deferredBoolean();
  mockSave.mockReturnValueOnce(pending.promise);
  const { result, rerender } = renderHook(() =>
    useDocumentPassword('document'),
  );
  await waitFor(() => expect(result.current.loading).toBe(false));
  let saved!: Promise<boolean>;
  act(() => {
    saved = result.current.save({ password: 'public-test-password' });
  });
  const signal = mockSave.mock.calls[0][2];
  mockIdentity = 'Bearer public-bob-session';
  rerender();
  let accepted = true;
  await act(async () => {
    pending.resolve(true);
    accepted = await saved;
  });
  expect(accepted).toBe(false);
  expect(signal.aborted).toBe(true);
  expect(result.current.configured).toBe(false);
});

it('rejects a save if credentials changed before a rerender or before submitting', async () => {
  const { result } = renderHook(() => useDocumentPassword('document'));
  await waitFor(() => expect(result.current.loading).toBe(false));
  mockIdentity = 'Bearer public-bob-session';
  let accepted = true;
  await act(async () => {
    accepted = await result.current.save({ password: 'must-not-send' });
  });
  expect(accepted).toBe(false);
  expect(mockSave).not.toHaveBeenCalled();
});

it('aborts and rejects completion after unmount', async () => {
  const pending = deferredBoolean();
  mockSave.mockReturnValueOnce(pending.promise);
  const { result, unmount } = renderHook(() => useDocumentPassword('document'));
  await waitFor(() => expect(result.current.loading).toBe(false));
  let saved!: Promise<boolean>;
  act(() => {
    saved = result.current.save({ password: 'public-password' });
  });
  const signal = mockSave.mock.calls[0][2];
  unmount();
  pending.resolve(true);
  expect(await saved).toBe(false);
  expect(signal.aborted).toBe(true);
});

it('does not let the initial status overwrite a newer password save', async () => {
  const pending = deferredBoolean();
  mockGet.mockReturnValueOnce(pending.promise);
  const { result } = renderHook(() => useDocumentPassword('document'));
  await act(async () => {
    await result.current.save({ password: 'public-password' });
  });
  await act(async () => {
    pending.resolve(false);
    await pending.promise;
  });
  expect(result.current.configured).toBe(true);
  expect(result.current.loading).toBe(false);
});
