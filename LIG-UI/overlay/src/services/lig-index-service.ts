import { registerNextServer } from '@/utils/register-server';

const IndexService = registerNextServer({
  cancelTransition: {
    url: (id: string) => `/api/v1/datasets/${encodeURIComponent(id)}/embedding-transition`,
    method: 'delete',
  },
} as const);

export const cancelEmbeddingTransition = (id: string) => IndexService.cancelTransition(id);
