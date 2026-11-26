let mockIdentity = 'Bearer public-alice-session';
jest.mock('./authorization-util', () => ({
  getAuthorization: () => mockIdentity,
}));

import { clearLlmCache, getCachedLlmList, setCachedLlmList } from './llm-cache';

beforeEach(() => {
  mockIdentity = 'Bearer public-alice-session';
  clearLlmCache();
  jest.restoreAllMocks();
});

it('keeps model metadata only in current-session memory', () => {
  const models = { model: 'alice-private-model' };
  setCachedLlmList(models, mockIdentity);
  expect(getCachedLlmList()).toEqual(models);
  expect(localStorage.getItem('ragflow_llm_list_cache')).toBeNull();
  mockIdentity = 'Bearer public-bob-session';
  expect(getCachedLlmList()).toBeNull();
});

it('does not reattribute an old response to whoever is currently logged in', () => {
  mockIdentity = 'Bearer public-bob-session';
  setCachedLlmList(
    { model: 'alice-private-model' },
    'Bearer public-alice-session',
  );
  expect(getCachedLlmList()).toBeNull();
});

it('expires stale metadata and clears it after explicit invalidation', () => {
  const time = jest.spyOn(Date, 'now').mockReturnValue(1000);
  setCachedLlmList({ model: 'old' }, mockIdentity);
  time.mockReturnValue(1000 + 5 * 60 * 1000 + 1);
  expect(getCachedLlmList()).toBeNull();
  setCachedLlmList({ model: 'new' }, mockIdentity);
  clearLlmCache();
  expect(getCachedLlmList()).toBeNull();
});

it('deletes the previous unscoped browser cache without reading or restoring it', () => {
  localStorage.setItem(
    'ragflow_llm_list_cache',
    '{"data":{"private":"old-user"}}',
  );
  clearLlmCache();
  expect(localStorage.getItem('ragflow_llm_list_cache')).toBeNull();
  expect(getCachedLlmList()).toBeNull();
});
