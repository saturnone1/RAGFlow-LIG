import { Button } from '@/components/ui/button';
import {
  useCancelEmbeddingMigration,
  useDatasetEmbeddingMigration,
} from '@/hooks/use-embedding-migration';
import { isEmbeddingMigrationActive } from '@/interfaces/database/embedding-migration';
import { useFetchKnowledgeBaseConfiguration } from '@/hooks/use-knowledge-request';
import { useFetchUserInfo } from '@/hooks/use-user-setting-request';
import { useFetchAllAddedModels } from '@/hooks/use-llm-request';
import { buildModelValue, getRealModelName } from '@/utils/llm-util';
import { useTranslation } from 'react-i18next';

export function EmbeddingMigrationPanel() {
  const { i18n } = useTranslation();
  const query = useDatasetEmbeddingMigration();
  const cancel = useCancelEmbeddingMigration();
  const { data: dataset } = useFetchKnowledgeBaseConfiguration();
  const { data: models } = useFetchAllAddedModels(
    undefined,
    dataset?.tenant_id,
  );
  const { data: user } = useFetchUserInfo();
  const korean = i18n.language.startsWith('ko');
  const job = query.data;
  const handleCancel = () => {
    if (job) cancel.mutate(job.id);
  };
  const handleRefresh = () => {
    void query.refetch();
  };
  if (query.isError) {
    return (
      <div
        role="alert"
        className="space-y-2 break-words rounded border border-border-button p-3 text-sm"
      >
        <p>
          {korean
            ? '임베딩 전환 상태를 확인하지 못했습니다.'
            : 'Could not read the embedding migration status.'}
        </p>
        <Button type="button" variant="outline" onClick={handleRefresh}>
          {korean ? '다시 확인' : 'Refresh'}
        </Button>
      </div>
    );
  }
  if (!job) return null;
  const target = models.find(
    (model) =>
      model.model_id === job.target_tenant_model_id ||
      model.model_id === job.target_embedding_id ||
      buildModelValue({
        model_name: getRealModelName(model.name),
        model_instance: model.instance_name,
        model_provider: model.provider_name,
      }) === job.target_embedding_id,
  );
  const targetLabel = target
    ? `${getRealModelName(target.name)} · ${target.instance_name} · ${target.provider_name}`
    : job.target_embedding_id;
  const active = isEmbeddingMigrationActive(job);
  const phase = {
    waiting: korean
      ? '진행 중인 작업 마무리 대기'
      : 'Waiting for active tasks to finish',
    building: korean
      ? '새 임베딩 색인 생성 중'
      : 'Building the new embedding index',
    completed: korean
      ? '새 임베딩 색인으로 전환 완료'
      : 'Switched to the new embedding index',
    failed: korean
      ? '전환 실패 · 기존 검색 유지'
      : 'Migration failed · Existing search retained',
    cancelled: korean
      ? '전환 취소 · 기존 검색 유지'
      : 'Migration cancelled · Existing search retained',
  }[job.phase];
  return (
    <section
      aria-label={korean ? '임베딩 모델 전환' : 'Embedding model migration'}
      className="space-y-2 break-words rounded border border-border-button bg-bg-card p-3 text-sm"
    >
      <p role="status" aria-live="polite" className="font-medium">
        {phase}
      </p>
      {active && (
        <p className="text-text-secondary">
          {korean
            ? '기존 검색은 계속 사용할 수 있습니다. 새 청킹과 청크 수정은 잠시 대기하며, 새 색인 검증이 끝나면 자동으로 전환됩니다.'
            : 'Existing search remains available. New ingestion and chunk edits wait until the new index is verified and switched automatically.'}
        </p>
      )}
      <p className="break-all text-text-secondary">
        {korean ? '대상 모델' : 'Target model'}: {targetLabel}
      </p>
      {job.phase === 'building' && (
        <p>
          {job.processed_chunks.toLocaleString()} /{' '}
          {job.total_chunks.toLocaleString()} {korean ? '청크' : 'chunks'}
        </p>
      )}
      {(job.phase === 'failed' || job.phase === 'cancelled') && (
        <p>
          {korean
            ? '모델 연결을 확인한 뒤 대상 모델을 다시 선택하고 저장하면 재시도합니다.'
            : 'Check the model connection, then select the target model and save again to retry.'}
        </p>
      )}
      {active && !!user?.id && dataset?.created_by === user.id && (
        <Button
          type="button"
          variant="outline"
          disabled={cancel.isPending}
          onClick={handleCancel}
        >
          {korean ? '전환 취소' : 'Cancel migration'}
        </Button>
      )}
      {cancel.isError && (
        <p role="alert">
          {korean
            ? '전환을 취소하지 못했습니다. 상태를 다시 확인해 주세요.'
            : 'Could not cancel. Refresh the migration status.'}
        </p>
      )}
    </section>
  );
}
