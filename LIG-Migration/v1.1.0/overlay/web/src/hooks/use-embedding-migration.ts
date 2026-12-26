import { EmbeddingMigrationKeys } from '@/constants/embedding-migration';
import {
  EmbeddingMigration,
  isEmbeddingMigrationActive,
} from '@/interfaces/database/embedding-migration';
import service from '@/services/embedding-migration-service';
import { getAuthorization } from '@/utils/authorization-util';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef } from 'react';
import {
  DatasetPipelineConfigurationKeys,
  useKnowledgeBaseId,
} from './use-knowledge-request';

export function useDatasetEmbeddingMigration(enabled = true) {
  const datasetId = useKnowledgeBaseId();
  const identity = getAuthorization();
  const client = useQueryClient();
  const prior = useRef<{ key: string; active: boolean }>();
  const query = useQuery<EmbeddingMigration | null>({
    queryKey: EmbeddingMigrationKeys.status(datasetId, identity),
    enabled: enabled && !!datasetId && !!identity,
    staleTime: 0,
    gcTime: 0,
    refetchIntervalInBackground: false,
    refetchInterval: ({ state }) =>
      isEmbeddingMigrationActive(state.data)
        ? 2_000
        : state.data == null
          ? 10_000
          : false,
    queryFn: async ({ signal }): Promise<EmbeddingMigration | null> => {
      const { data } = await service.status(
        {
          datasetId,
          signal,
          headers: { Authorization: identity },
          skipToken: true,
          sessionIdentity: identity,
        },
        true,
      );
      if (data.code !== 0)
        throw new Error('Could not read embedding migration');
      const job = data.data as EmbeddingMigration | null;
      if (job && job.dataset_id !== datasetId)
        throw new Error('Embedding migration scope mismatch');
      return job;
    },
  });
  useEffect(() => {
    const key = `${identity}:${datasetId}`;
    const active = isEmbeddingMigrationActive(query.data);
    if (
      prior.current?.key === key &&
      prior.current.active &&
      query.data &&
      !active
    ) {
      void client.invalidateQueries({
        queryKey: DatasetPipelineConfigurationKeys.detail(datasetId),
      });
    }
    prior.current = { key, active };
  }, [client, datasetId, identity, query.data]);
  return query;
}

export function useCancelEmbeddingMigration() {
  const datasetId = useKnowledgeBaseId();
  const identity = getAuthorization();
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (migrationId: string) => {
      const { data } = await service.cancel(
        {
          datasetId,
          migrationId,
          headers: { Authorization: identity },
          skipToken: true,
          sessionIdentity: identity,
        },
        true,
      );
      if (data.code !== 0)
        throw new Error('Could not cancel embedding migration');
    },
    onSuccess: () =>
      client.invalidateQueries({
        queryKey: EmbeddingMigrationKeys.status(datasetId, identity),
      }),
  });
}
