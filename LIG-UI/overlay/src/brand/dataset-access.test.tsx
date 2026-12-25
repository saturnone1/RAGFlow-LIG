import { cleanup, render, screen } from '@testing-library/react';
import { DatasetAccessBadge } from './dataset-access';

jest.mock('@/hooks/use-knowledge-request', () => ({ useFetchKnowledgeBaseConfiguration: jest.fn() }));
jest.mock('@/hooks/use-user-setting-request', () => ({ useFetchUserInfo: () => ({ data: { id: 'alice', nickname: 'Alice' } }), useListTenantUser: jest.fn() }));
jest.mock('react-i18next', () => ({ useTranslation: () => ({ i18n: { resolvedLanguage: 'ko' } }) }));
afterEach(cleanup);

test('configuration without nickname displays the authenticated owner name', () => {
  render(<DatasetAccessBadge dataset={JSON.parse('{"tenant_id":"alice","permission":"me"}')} />);
  expect(screen.getByText('Alice')).toBeTruthy();
  expect(screen.getByTitle('소유자: Alice')).toBeTruthy();
  expect(screen.queryByText(/undefined/)).toBeNull();
});

test('another owner never inherits the current account nickname', () => {
  render(<DatasetAccessBadge dataset={JSON.parse('{"tenant_id":"bob","permission":"team"}')} />);
  expect(screen.getByTitle('소유자: bob')).toBeTruthy();
  expect(screen.queryByText('Alice')).toBeNull();
});
