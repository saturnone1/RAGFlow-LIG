import { fireEvent, render, screen } from '@testing-library/react';
import DatasetWrapper from './index';

let mockState: Record<string, unknown>;
const mockRefetch = jest.fn();
jest.mock('@/hooks/use-knowledge-request', () => ({
  useFetchKnowledgeBaseConfiguration: () => ({
    ...mockState,
    refetch: mockRefetch,
  }),
}));
jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
jest.mock('react-router', () => ({
  Outlet: () => <div>protected document controls</div>,
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}));
jest.mock('./sidebar', () => ({ SideBar: () => <div>dataset sidebar</div> }));
jest.mock('@/pages/agent/context', () => {
  const React = require('react');
  return { OwnerTenantIdContext: React.createContext('') };
});
jest.mock('@/pages/dataset/contexts/knowledge-base-context', () => ({
  KnowledgeBaseProvider: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
}));

it('does not mount document controls while the dataset is loading', () => {
  mockState = { data: {}, loading: true };
  render(<DatasetWrapper />);
  expect(screen.getByRole('status')).toHaveTextContent(
    'setting.datasetLoading',
  );
  expect(
    screen.queryByText('protected document controls'),
  ).not.toBeInTheDocument();
});

it('shows a persistent retry instead of a writable empty dataset on denied or failed reads', () => {
  mockState = { data: {}, loading: false, isError: true };
  render(<DatasetWrapper />);
  expect(screen.getByRole('alert')).toHaveTextContent(
    'setting.datasetUnavailable',
  );
  expect(
    screen.queryByText('protected document controls'),
  ).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'setting.retryLoad' }));
  expect(mockRefetch).toHaveBeenCalled();
});

it('mounts the dataset only after its identity has been loaded', () => {
  mockState = { data: { id: 'dataset', tenant_id: 'owner' }, loading: false };
  render(<DatasetWrapper />);
  expect(screen.getByText('protected document controls')).toBeInTheDocument();
});
