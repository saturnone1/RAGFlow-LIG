import { fireEvent, render, screen } from '@testing-library/react';
import { Sidebar } from './sidebar';

let mockLoading = false;
let mockError = false;
const mockRetry = jest.fn();
jest.mock('@/hooks/use-llm-request', () => ({
  useFetchAvailableProviders: () => ({
    data: [],
    loading: mockLoading,
    isError: mockError,
    refetch: mockRetry,
  }),
  useFetchAddedProviders: () => ({
    data: [],
    isError: false,
    refetch: mockRetry,
  }),
}));
jest.mock('@/components/svg-icon', () => ({ LlmIcon: () => null }));
jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
beforeEach(() => {
  mockLoading = false;
  mockError = false;
  mockRetry.mockClear();
});

it('does not present an empty model list as the result of a pending request', () => {
  mockLoading = true;
  render(<Sidebar selection="default" onSelect={jest.fn()} />);
  expect(screen.getByRole('status')).toHaveTextContent(
    'setting.providersLoading',
  );
  expect(screen.queryByText('setting.empty')).not.toBeInTheDocument();
});

it('separates a failed request from an empty model list and offers retry', () => {
  mockError = true;
  render(<Sidebar selection="default" onSelect={jest.fn()} />);
  expect(screen.getByRole('alert')).toHaveTextContent(
    'setting.providersLoadFailed',
  );
  expect(screen.queryByText('setting.empty')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'setting.retryLoad' }));
  expect(mockRetry).toHaveBeenCalled();
});
