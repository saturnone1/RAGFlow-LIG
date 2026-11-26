export const EmbeddingMigrationKeys = {
  status: (datasetId: string, identity: string) =>
    ['embeddingMigration', datasetId, identity] as const,
};
