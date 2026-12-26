import { fireEvent, render, screen } from '@testing-library/react';
import { EmbeddingMigrationPanel } from './embedding-migration';

let mockLanguage = 'ko';
const mockCancel = jest.fn();
const mockRefresh = jest.fn();
let mockOwner = true;
let mockJob: Record<string, unknown> | null;
let mockError = false;
let mockModels: Record<string, string>[] = [];
jest.mock('@/hooks/use-llm-request', () => ({
  useFetchAllAddedModels: () => ({ data: mockModels }),
}));
jest.mock('react-i18next', () => ({
  useTranslation: () => ({ i18n: { language: mockLanguage } }),
}));
jest.mock('@/hooks/use-embedding-migration', () => ({
  useDatasetEmbeddingMigration: () => ({
    data: mockJob,
    isError: mockError,
    refetch: mockRefresh,
  }),
  useCancelEmbeddingMigration: () => ({
    mutate: mockCancel,
    isPending: false,
    isError: false,
  }),
}));
jest.mock('@/hooks/use-knowledge-request', () => ({
  useFetchKnowledgeBaseConfiguration: () => ({ data: { created_by: 'owner' } }),
}));
jest.mock('@/hooks/use-user-setting-request', () => ({
  useFetchUserInfo: () => ({ data: { id: mockOwner ? 'owner' : 'member' } }),
}));

beforeEach(() => {
  jest.clearAllMocks();
  mockLanguage = 'ko';
  mockOwner = true;
  mockError = false;
  mockModels = [];
  mockJob = {
    id: 'job',
    dataset_id: 'dataset',
    phase: 'building',
    target_embedding_id: 'new-model',
    processed_chunks: 7,
    total_chunks: 10,
  };
});

it('explains retained search and temporary write pause, and cancels the exact job', () => {
  render(<EmbeddingMigrationPanel />);
  expect(screen.getByRole('status')).toHaveTextContent(
    '새 임베딩 색인 생성 중',
  );
  expect(screen.getByText(/기존 검색은 계속/)).toHaveTextContent(
    '새 청킹과 청크 수정은 잠시 대기',
  );
  expect(screen.getByText('7 / 10 청크')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: '전환 취소' }));
  expect(mockCancel).toHaveBeenCalledWith('job');
});

it('does not offer a read-only team member a cancel action', () => {
  mockOwner = false;
  render(<EmbeddingMigrationPanel />);
  expect(
    screen.queryByRole('button', { name: '전환 취소' }),
  ).not.toBeInTheDocument();
  expect(screen.getByRole('status')).toBeInTheDocument();
});

it('explains failed migration and retry without claiming the model was switched', () => {
  mockLanguage = 'en';
  mockJob = { ...mockJob, phase: 'failed' };
  render(<EmbeddingMigrationPanel />);
  expect(screen.getByRole('status')).toHaveTextContent(
    'Existing search retained',
  );
  expect(
    screen.getByText(/select the target model and save again/),
  ).toBeInTheDocument();
  expect(
    screen.queryByRole('button', { name: 'Cancel migration' }),
  ).not.toBeInTheDocument();
});

it('reports status request failures separately from a failed build', () => {
  mockError = true;
  render(<EmbeddingMigrationPanel />);
  expect(screen.getByRole('alert')).toHaveTextContent(
    '상태를 확인하지 못했습니다',
  );
  fireEvent.click(screen.getByRole('button', { name: '다시 확인' }));
  expect(mockRefresh).toHaveBeenCalled();
});

it('shows the model and instance names instead of an opaque database ID', () => {
  mockModels = [
    {
      model_id: 'new-model',
      name: '/models/Qwen3-Embedding-8B',
      instance_name: 'Company',
      provider_name: 'OpenAI-API-Compatible',
    },
  ];
  render(<EmbeddingMigrationPanel />);
  expect(screen.getByText(/대상 모델:/)).toHaveTextContent(
    '/models/Qwen3-Embedding-8B · Company · OpenAI-API-Compatible',
  );
  expect(screen.getByText(/대상 모델:/)).not.toHaveTextContent('new-model');
});

it('retains the exact reference if the historical model is no longer listed', () => {
  render(<EmbeddingMigrationPanel />);
  expect(screen.getByText(/대상 모델:/)).toHaveTextContent('new-model');
});
