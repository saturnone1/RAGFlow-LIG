const mockRemove = jest.fn();
const mockRedirect = jest.fn();
const mockNotification = jest.fn();
const mockCache = jest.fn();
const mockClearCache = jest.fn();
const mockEnterprise = jest.fn();
let mockIdentity = 'Bearer public-alice-session';

jest.mock('@/components/ui/message', () => ({
  __esModule: true,
  default: { error: jest.fn() },
}));
jest.mock('@/utils/notification', () => ({
  __esModule: true,
  default: { error: mockNotification },
}));
jest.mock('@/locales/config', () => ({
  __esModule: true,
  default: { t: (key: string) => key },
}));
jest.mock('@/ee/utils/response-private', () => ({
  handleEnterpriseResponseError: (...args: unknown[]) =>
    mockEnterprise(...args),
}));
jest.mock('@/utils/authorization-util', () => ({
  __esModule: true,
  default: { removeAll: mockRemove },
  getAuthorization: () => mockIdentity,
  redirectToLogin: mockRedirect,
}));
jest.mock('./llm-cache', () => ({
  setCachedLlmList: (...args: unknown[]) => mockCache(...args),
  clearLlmCache: () => mockClearCache(),
}));
jest.mock('./llm-util', () => ({ addTenantParams: (data: unknown) => data }));
jest.mock('./common-util', () => ({
  convertTheKeysOfTheObjectToSnake: (data: unknown) => data,
  isFormData: (data: unknown) => data instanceof FormData,
}));

function loadRequest() {
  let request: ReturnType<typeof require>;
  jest.isolateModules(() => {
    request = require('./next-request').default;
  });
  return request;
}

function response(config: unknown, data: unknown) {
  return { config, data, status: 200, statusText: 'OK', headers: {} };
}

beforeEach(() => {
  jest.clearAllMocks();
  mockEnterprise.mockReset().mockResolvedValue(false);
  mockIdentity = 'Bearer public-alice-session';
});

it('ignores stale successful model responses instead of populating another account cache', async () => {
  const request = loadRequest();
  const pending = request.get('/v1/llm/my_llms', {
    adapter: async (config: unknown) => {
      mockIdentity = 'Bearer public-bob-session';
      return response(config, { code: 0, data: { private: 'alice-models' } });
    },
  });
  await expect(pending).rejects.toMatchObject({ code: 'ERR_CANCELED' });
  expect(mockCache).not.toHaveBeenCalled();
  expect(mockNotification).not.toHaveBeenCalled();
});

it('does not clear the new session when a previous session returns an application 401', async () => {
  const request = loadRequest();
  await expect(
    request.get('/v1/document_password/id', {
      adapter: async (config: unknown) => {
        mockIdentity = 'Bearer public-bob-session';
        return response(config, { code: 401, message: 'old session expired' });
      },
    }),
  ).rejects.toMatchObject({ code: 'ERR_CANCELED' });
  expect(mockRemove).not.toHaveBeenCalled();
  expect(mockRedirect).not.toHaveBeenCalled();
});

it('does not clear the new session when a previous session returns an HTTP 401', async () => {
  const request = loadRequest();
  await expect(
    request.get('/v1/document_password/id', {
      adapter: async (config: unknown) => {
        mockIdentity = 'Bearer public-bob-session';
        throw {
          config,
          response: { status: 401, data: { message: 'old session expired' } },
        };
      },
    }),
  ).rejects.toMatchObject({ code: 'ERR_CANCELED' });
  expect(mockRemove).not.toHaveBeenCalled();
  expect(mockRedirect).not.toHaveBeenCalled();
});

it('fences captured-session requests before dispatch if the account already changed', async () => {
  const request = loadRequest();
  const adapter = jest.fn();
  mockIdentity = 'Bearer public-bob-session';
  await expect(
    request.put(
      '/v1/document_password/id',
      { password: 'must-not-dispatch' },
      {
        sessionIdentity: 'Bearer public-alice-session',
        skipToken: true,
        headers: { Authorization: 'Bearer public-alice-session' },
        adapter,
      },
    ),
  ).rejects.toMatchObject({ code: 'ERR_CANCELED' });
  expect(adapter).not.toHaveBeenCalled();
});

it('allows explicit non-session API credentials without confusing them with web ownership', async () => {
  const request = loadRequest();
  const result = await request.get('/shared-api', {
    skipToken: true,
    headers: { Authorization: 'Bearer public-specific-api-key' },
    adapter: async (config: { headers: { get: (key: string) => string } }) => {
      expect(config.headers.get('Authorization')).toBe(
        'Bearer public-specific-api-key',
      );
      return response(config, { code: 0, data: 'ok' });
    },
  });
  expect(result.data.data).toBe('ok');
});

it('keeps normal model caching and current-session expiration behavior', async () => {
  const request = loadRequest();
  await request.get('/v1/llm/my_llms', {
    adapter: async (config: unknown) =>
      response(config, { code: 0, data: { public: 'current-models' } }),
  });
  expect(mockCache).toHaveBeenCalledWith(
    { public: 'current-models' },
    mockIdentity,
  );
  await request.get('/expired', {
    adapter: async (config: unknown) =>
      response(config, { code: 401, message: 'expired' }),
  });
  expect(mockRemove).toHaveBeenCalledTimes(1);
  expect(mockRedirect).toHaveBeenCalledTimes(1);
});

it('rechecks session ownership after asynchronous error processing', async () => {
  const request = loadRequest();
  mockEnterprise.mockImplementationOnce(async () => {
    mockIdentity = 'Bearer public-bob-session';
    return false;
  });
  await expect(
    request.get('/private-error', {
      adapter: async (config: unknown) =>
        response(config, { code: 500, message: 'previous-owner-detail' }),
    }),
  ).rejects.toMatchObject({ code: 'ERR_CANCELED' });
  expect(mockNotification).not.toHaveBeenCalled();
});

it('invalidates model metadata immediately after a successful model write without response data', async () => {
  const request = loadRequest();
  await request.delete('/api/v1/llm/providers/provider/instances/name', {
    adapter: async (config: unknown) => response(config, { code: 0 }),
  });
  expect(mockClearCache).toHaveBeenCalledTimes(1);
});

it('preserves handled missing-folder responses without global notifications', async () => {
  const request = loadRequest();
  const result = await request.get('/files', {
    skipErrorCodes: [404],
    adapter: async (config: unknown) =>
      response(config, { code: 404, message: 'folder removed' }),
  });
  expect(result.data.code).toBe(404);
  expect(mockNotification).not.toHaveBeenCalled();
  expect(mockEnterprise).not.toHaveBeenCalled();
});

it('does not let handled errors disable current-session authorization failures', async () => {
  const request = loadRequest();
  await request.get('/files', {
    skipErrorCodes: [401, 404],
    adapter: async (config: unknown) =>
      response(config, { code: 401, message: 'expired' }),
  });
  expect(mockRemove).toHaveBeenCalledTimes(1);
  expect(mockRedirect).toHaveBeenCalledTimes(1);
});

it('discards private download bytes after an account switch', async () => {
  const request = loadRequest();
  await expect(
    request.get('/file/private', {
      responseType: 'blob',
      adapter: async (config: unknown) => {
        mockIdentity = 'Bearer public-bob-session';
        return response(config, new Blob(['alice-private-file']));
      },
    }),
  ).rejects.toMatchObject({ code: 'ERR_CANCELED' });
  expect(mockNotification).not.toHaveBeenCalled();
});
