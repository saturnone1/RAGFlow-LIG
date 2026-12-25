import { act, fireEvent, render, screen } from '@testing-library/react';
import { ClientOcrStatus } from './client-ocr-status';
import clientOcrService from '@/services/client-ocr-service';
import {
  useClientOcrDevices,
  useRemoveClientOcrDevice,
} from '@/hooks/use-client-ocr';

let MockSelection = 'client-deepdoc';
jest.mock('react-hook-form', () => ({
  useFormContext: () => ({ control: {} }),
  useWatch: () => MockSelection,
}));
jest.mock('react-i18next', () => ({
  useTranslation: () => ({ i18n: { language: 'en' } }),
}));
jest.mock('@/utils/authorization-util', () => ({
  getAuthorization: () => 'Bearer account-a',
}));
jest.mock('@/hooks/use-client-ocr', () => ({
  useClientOcrDevices: jest.fn(),
  useRemoveClientOcrDevice: jest.fn(),
}));
jest.mock('@/services/client-ocr-service', () => ({
  __esModule: true,
  default: { check: jest.fn() },
}));
jest.mock('@/components/ui/button', () => ({
  Button: ({ children, onClick, type, disabled }: any) => (
    <button onClick={onClick} type={type} disabled={disabled}>
      {children}
    </button>
  ),
}));

const Refetch = jest.fn();
const Remove = jest.fn();
beforeEach(() => {
  jest.clearAllMocks();
  MockSelection = 'client-deepdoc';
  Remove.mockReset().mockResolvedValue(undefined);
  jest.mocked(useRemoveClientOcrDevice).mockReturnValue({
    mutateAsync: Remove,
    isPending: false,
  } as any);
  jest.mocked(useClientOcrDevices).mockReturnValue({
    data: [{ id: 'pc-a', engine: 'deepdoc' }],
    isPending: false,
    isError: false,
    isFetching: false,
    refetch: Refetch,
  } as any);
});

function deferred() {
  let resolve!: (value: any) => void;
  const promise = new Promise<any>((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

it('clears a successful health check on device refresh and deletion', async () => {
  jest
    .mocked(clientOcrService.check)
    .mockResolvedValue({ data: { code: 0 } } as any);
  const view = render(<ClientOcrStatus name="parser" />);
  fireEvent.click(screen.getByText('Check connection'));
  await screen.findByText('Your OCR device is ready.');
  fireEvent.click(screen.getByText('Refresh devices'));
  expect(
    screen.queryByText('Your OCR device is ready.'),
  ).not.toBeInTheDocument();
  expect(Refetch).toHaveBeenCalledTimes(1);
  jest.mocked(useClientOcrDevices).mockReturnValue({
    data: [],
    isPending: false,
    isError: false,
    refetch: Refetch,
  } as any);
  view.rerender(<ClientOcrStatus name="parser" />);
  expect(screen.getByText(/No registered device/)).toBeInTheDocument();
  expect(
    screen.getByText(/HTTP and unverified HTTPS need no CA files/),
  ).toBeInTheDocument();
});

it('ignores older checks that finish after the latest check', async () => {
  const first = deferred(),
    second = deferred();
  jest
    .mocked(clientOcrService.check)
    .mockReturnValueOnce(first.promise)
    .mockReturnValueOnce(second.promise);
  render(<ClientOcrStatus name="parser" />);
  fireEvent.click(screen.getByText('Check connection'));
  fireEvent.click(screen.getByText('Check connection'));
  await act(async () => {
    second.resolve({ data: { code: 0 } });
    await second.promise;
  });
  await act(async () => {
    first.resolve({ data: { code: 400 } });
    await first.promise;
  });
  expect(screen.getByText('Your OCR device is ready.')).toBeInTheDocument();
  const [config, native] = jest.mocked(clientOcrService.check).mock.calls[0];
  expect(native).toBe(true);
  expect(config).toMatchObject({
    skipToken: true,
    headers: { Authorization: 'Bearer account-a' },
  });
  expect((config as any).signal.aborted).toBe(true);
});

it('discards a response from before an engine switch away and back', async () => {
  const request = deferred();
  jest.mocked(clientOcrService.check).mockReturnValueOnce(request.promise);
  const view = render(<ClientOcrStatus name="parser" />);
  fireEvent.click(screen.getByText('Check connection'));
  MockSelection = 'client-paddleocr-vl';
  view.rerender(<ClientOcrStatus name="parser" />);
  MockSelection = 'client-deepdoc';
  view.rerender(<ClientOcrStatus name="parser" />);
  await act(async () => {
    request.resolve({ data: { code: 0 } });
    await request.promise;
  });
  expect(
    screen.queryByText('Your OCR device is ready.'),
  ).not.toBeInTheDocument();
});

it('distinguishes offline PCs from connected engines that are not ready', () => {
  jest.mocked(useClientOcrDevices).mockReturnValue({
    data: [{ id: 'pc-a', engine: 'deepdoc', ready: true, online: false }],
    isPending: false,
    isError: false,
    refetch: Refetch,
  } as any);
  const view = render(<ClientOcrStatus name="parser" />);
  expect(screen.getByText(/Your PC is offline/)).toBeInTheDocument();
  jest.mocked(useClientOcrDevices).mockReturnValue({
    data: [{ id: 'pc-a', engine: 'deepdoc', ready: false, online: true }],
    isPending: false,
    isError: false,
    refetch: Refetch,
  } as any);
  view.rerender(<ClientOcrStatus name="parser" />);
  expect(
    screen.getByText(/connected, but its OCR engine is not ready/),
  ).toBeInTheDocument();
});

it('does not retain a successful check after a client becomes unready', async () => {
  jest
    .mocked(clientOcrService.check)
    .mockResolvedValue({ data: { code: 0 } } as any);
  const view = render(<ClientOcrStatus name="parser" />);
  fireEvent.click(screen.getByText('Check connection'));
  await screen.findByText('Your OCR device is ready.');
  jest.mocked(useClientOcrDevices).mockReturnValue({
    data: [{ id: 'pc-a', engine: 'deepdoc', ready: false, online: true }],
    isPending: false,
    isError: false,
    refetch: Refetch,
  } as any);
  view.rerender(<ClientOcrStatus name="parser" />);
  expect(
    screen.queryByText('Your OCR device is ready.'),
  ).not.toBeInTheDocument();
  expect(screen.getByText(/OCR engine is not ready/)).toBeInTheDocument();
});

it('describes API-key pull registration instead of per-device certificate setup', () => {
  jest.mocked(useClientOcrDevices).mockReturnValue({
    data: [],
    isPending: false,
    isError: false,
    refetch: Refetch,
  } as any);
  render(<ClientOcrStatus name="parser" />);
  expect(screen.getByText(/your own RAGFlow API key/)).toBeInTheDocument();
  expect(screen.queryByText(/Prepare its certificate/)).not.toBeInTheDocument();
});

it('removes only the selected personal engine registration and explains restart behavior', async () => {
  render(<ClientOcrStatus name="parser" />);
  expect(
    screen.getByText(/does not take registration back automatically/),
  ).toHaveTextContent('Restart your PC OCR runner');
  fireEvent.click(screen.getByText('Remove registration'));
  await act(async () => {
    await Promise.resolve();
  });
  expect(Remove).toHaveBeenCalledWith('deepdoc');
});

it('keeps removal unavailable during a pending request', () => {
  jest.mocked(useRemoveClientOcrDevice).mockReturnValue({
    mutateAsync: Remove,
    isPending: true,
  } as any);
  render(<ClientOcrStatus name="parser" />);
  expect(screen.getByText('Remove registration')).toBeDisabled();
  fireEvent.click(screen.getByText('Remove registration'));
  expect(Remove).not.toHaveBeenCalled();
});

it('clears an old successful check before a failed removal', async () => {
  jest
    .mocked(clientOcrService.check)
    .mockResolvedValue({ data: { code: 0 } } as any);
  Remove.mockRejectedValueOnce(new Error('unavailable'));
  render(<ClientOcrStatus name="parser" />);
  fireEvent.click(screen.getByText('Check connection'));
  await screen.findByText('Your OCR device is ready.');
  fireEvent.click(screen.getByText('Remove registration'));
  await screen.findByText('Could not remove the device registration. Retry.');
  expect(
    screen.queryByText('Your OCR device is ready.'),
  ).not.toBeInTheDocument();
});

it('shows removal failures even when the registered PC is offline', async () => {
  jest.mocked(useClientOcrDevices).mockReturnValue({
    data: [{ id: 'pc-a', engine: 'deepdoc', ready: true, online: false }],
    isPending: false,
    isError: false,
    isFetching: false,
    refetch: Refetch,
  } as any);
  Remove.mockRejectedValueOnce(new Error('unavailable'));
  render(<ClientOcrStatus name="parser" />);
  fireEvent.click(screen.getByText('Remove registration'));
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Could not remove the device registration. Retry.',
  );
});
