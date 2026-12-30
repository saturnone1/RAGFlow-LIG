const mockRequest = jest.fn().mockResolvedValue({ data: { code: 0 } });
jest.mock('@/utils/next-request', () => ({
  __esModule: true,
  default: (config: unknown) => mockRequest(config),
}));
import llmService from './llm-service';

it.each([
  'verifyProviderConnection',
  'addProviderInstance',
  'updateProviderInstance',
  'addInstanceModel',
  'editInstanceModel',
  'patchInstanceModel',
] as const)(
  '%s waits for the server-owned inference deadline, not the generic five-minute UI timer',
  async (operation) => {
    await llmService[operation]({
      providerName: 'fixture',
      instanceName: 'test',
      modelName: 'slow',
    });
    expect(mockRequest).toHaveBeenLastCalledWith(
      expect.objectContaining({ timeout: 0 }),
    );
  },
);
