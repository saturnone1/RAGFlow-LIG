import { DatasetConfigurationKeys } from '@/hooks/use-knowledge-request';
import { cancelEmbeddingTransition } from '@/services/lig-index-service';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import message from '@/components/ui/message';

export function useCancelEmbeddingTransition(id?: string) {
  const client = useQueryClient();
  const { mutateAsync, isPending } = useMutation({
    mutationFn: async () => {
      if (!id) throw new Error('Dataset ID is required');
      const { data } = await cancelEmbeddingTransition(id);
      if (data.code !== 0) throw new Error(data.message || 'Could not cancel embedding transition');
      return data;
    },
    onSuccess: () => client.invalidateQueries({ queryKey: DatasetConfigurationKeys.detail(id) }),
    onError: (error) => message.error(error.message),
  });
  return { cancel: mutateAsync, loading: isPending };
}
