import request from '@/utils/next-request';
import api from '@/utils/api';
import fileManagerService, {
  connectFilesToDatasets,
} from './file-manager-service';
import userService, { addTenantUser } from './user-service';
import mcpServerService from './mcp-server-service';
import chatChannelService, { updateChatChannel } from './chat-channel-service';
import { createDocument, uploadDocument, updateKb } from './knowledge-service';

jest.mock('@/utils/next-request', () => {
  const transport = Object.assign(jest.fn(), {
    get: jest.fn(),
    post: jest.fn(),
    put: jest.fn(),
    patch: jest.fn(),
    delete: jest.fn(),
  });
  return { __esModule: true, default: transport };
});

beforeEach(() => jest.clearAllMocks());

it('sends registered GET parameters as a query and preserves handled folder errors', async () => {
  await fileManagerService.listFile({ parent_id: 'root', page: 2 });
  expect(request).toHaveBeenCalledWith({
    url: api.listFile,
    method: 'get',
    params: { parent_id: 'root', page: 2 },
    skipErrorCodes: [404],
  });
});

it('uses encoded file IDs without an overloaded second argument and keeps blobs', async () => {
  await fileManagerService.getFile('file/a');
  expect(request).toHaveBeenLastCalledWith({
    url: `${api.getFile}/file%2Fa`,
    method: 'get',
    responseType: 'blob',
    params: undefined,
  });
  await fileManagerService.getAllParentFolder(
    { id: 'folder/a', params: { tenant_id: 'owner' } },
    true,
  );
  expect(request).toHaveBeenLastCalledWith({
    url: `${api.getAllParentFolder}/folder%2Fa/ancestors`,
    method: 'get',
    id: 'folder/a',
    params: { tenant_id: 'owner' },
    skipErrorCodes: [404],
  });
});

it('sends registered writes as the actual body, not a nested data envelope', async () => {
  await chatChannelService.chatChannelSet({ name: 'channel' });
  expect(request).toHaveBeenCalledWith({
    url: api.chatChannelSet,
    method: 'post',
    data: { name: 'channel' },
  });
  await userService.login({
    email: 'alice@example.test',
    password: 'password',
  });
  expect(request).toHaveBeenLastCalledWith({
    url: api.login,
    method: 'post',
    data: { email: 'alice@example.test', password: 'password' },
  });
});

it('keeps direct model/MCP/team writes free of a transport envelope', async () => {
  await mcpServerService.create({ name: 'mcp' });
  expect(request.post).toHaveBeenCalledWith(api.createMcpServer, {
    name: 'mcp',
  });
  await updateChatChannel('channel', { name: 'updated' });
  expect(request.patch).toHaveBeenCalledWith(api.chatChannelUpdate('channel'), {
    name: 'updated',
  });
  await addTenantUser('team', 'alice@example.test');
  expect(request.post).toHaveBeenCalledWith(api.addTenantUser('team'), {
    email: 'alice@example.test',
  });
});

it('preserves multipart uploads and dataset metadata bodies', async () => {
  jest.mocked(request.post).mockResolvedValue({ data: { code: 0 } });
  const form = new FormData();
  form.append('file', new Blob(['pdf']), 'test.pdf');
  await uploadDocument('dataset', form);
  expect(request.post).toHaveBeenCalledWith(
    api.documentUpload('dataset'),
    form,
  );
  await createDocument('dataset', 'name');
  expect(request.post).toHaveBeenCalledWith(api.documentCreate('dataset'), {
    name: 'name',
  });
  await updateKb('dataset', { name: 'updated' });
  expect(request.put).toHaveBeenCalledWith(api.updateKb('dataset'), {
    name: 'updated',
  });
});

it('keeps file linking query mode separate from its body and deletes keys bodylessly', async () => {
  await connectFilesToDatasets(
    { fileIds: ['file'], kbIds: ['dataset'] },
    'add',
  );
  expect(request.post).toHaveBeenCalledWith(
    api.connectFileToKnowledge,
    { fileIds: ['file'], kbIds: ['dataset'] },
    { params: { mode: 'add' } },
  );
  await userService.removeToken('token/a');
  expect(request.delete).toHaveBeenCalledWith(
    `${api.removeSystemToken}/token%2Fa`,
  );
});
