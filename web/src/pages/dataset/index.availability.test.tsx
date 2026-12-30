import { fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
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
  initReactI18next: { type: '3rdParty', init: () => undefined },
  useTranslation: () => ({ t: (key: string) => key }),
}));
jest.mock('react-router', () => ({
  ...jest.requireActual('react-router'),
  Outlet: () => <div>protected document controls</div>,
}));
jest.mock('@/hooks/use-dataset-sidebar-collapse', () => ({
  useDatasetSidebarCollapse: () => ({
    collapsed: false,
    setCollapsed: jest.fn(),
  }),
}));
jest.mock('@/layouts/components/app-sidebar/use-sidebar-collapse', () => ({
  useSidebarCollapse: () => ({ setCollapsed: jest.fn() }),
}));
jest.mock('./sidebar', () => ({
  DatasetSidebar: () => <div>dataset sidebar</div>,
}));
jest.mock('@/pages/agent/context', () => {
  const React = require('react');
  return { ResourceTenantIdContext: React.createContext('') };
});
jest.mock('@/pages/dataset/contexts/knowledge-base-context', () => ({
  KnowledgeBaseProvider: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
}));

it('does not mount document controls while the dataset is loading', () => {
  mockState = { data: {}, loading: true };
  render(
    <MemoryRouter>
      <DatasetWrapper />
    </MemoryRouter>,
  );
  expect(screen.getByRole('status')).toHaveTextContent(
    'setting.datasetLoading',
  );
  expect(
    screen.queryByText('protected document controls'),
  ).not.toBeInTheDocument();
});

it('shows a persistent retry instead of a writable empty dataset on denied or failed reads', () => {
  mockState = { data: {}, loading: false, isError: true };
  render(
    <MemoryRouter>
      <DatasetWrapper />
    </MemoryRouter>,
  );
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
  render(
    <MemoryRouter>
      <DatasetWrapper />
    </MemoryRouter>,
  );
  expect(screen.getByText('protected document controls')).toBeInTheDocument();
});
