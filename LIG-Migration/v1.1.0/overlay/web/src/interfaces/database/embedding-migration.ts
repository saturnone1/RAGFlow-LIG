export interface EmbeddingMigration {
  id: string;
  dataset_id: string;
  phase: 'waiting' | 'building' | 'completed' | 'failed' | 'cancelled';
  target_embedding_id: string;
  target_tenant_model_id: string;
  processed_chunks: number;
  total_chunks: number;
  vector_dimension: number;
  message: string;
}

export function isEmbeddingMigrationActive(job?: EmbeddingMigration | null) {
  return job?.phase === 'waiting' || job?.phase === 'building';
}
