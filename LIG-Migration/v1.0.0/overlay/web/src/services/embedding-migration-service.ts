import { registerNextServer } from '@/utils/register-server';

const Methods = {
  status: {
    url: ({ datasetId }: { datasetId: string }) =>
      `/api/v1/datasets/${encodeURIComponent(datasetId)}/embedding-migration`,
    method: 'get',
  },
  cancel: {
    url: ({
      datasetId,
      migrationId,
    }: {
      datasetId: string;
      migrationId: string;
    }) =>
      `/api/v1/datasets/${encodeURIComponent(datasetId)}/embedding-migration/${encodeURIComponent(migrationId)}/cancel`,
    method: 'post',
  },
};

export default registerNextServer<keyof typeof Methods>(Methods);
