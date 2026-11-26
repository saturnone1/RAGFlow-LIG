import { registerNextServer } from '@/utils/register-server';

const Methods = {
  policy: { url: '/v1/client_ocr/policy', method: 'get' },
  devices: { url: '/v1/client_ocr/devices', method: 'get' },
  check: {
    url: ({ engine }: { engine: string }) =>
      `/v1/client_ocr/devices/${encodeURIComponent(engine)}/check`,
    method: 'post',
  },
  remove: {
    url: ({ engine }: { engine: string }) =>
      `/v1/client_ocr/devices/${encodeURIComponent(engine)}`,
    method: 'delete',
  },
};

export default registerNextServer<keyof typeof Methods>(Methods);
