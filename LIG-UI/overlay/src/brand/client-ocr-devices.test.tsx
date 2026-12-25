import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { useWatch } from 'react-hook-form';
import { getAuthorization } from '@/utils/authorization-util';
import { ClientOcrDevices } from './client-ocr-devices';

jest.mock('react-hook-form', () => ({ useFormContext: () => ({ control: {} }), useWatch: jest.fn() }));
jest.mock('@/utils/authorization-util', () => ({ getAuthorization: jest.fn() }));

beforeEach(() => {
  (useWatch as jest.Mock).mockReturnValue('Client-DeepDOC');
  (getAuthorization as jest.Mock).mockReturnValue('test-alice');
  global.fetch = jest.fn().mockResolvedValue({ ok: true, json: async () => ({ code: 0, data: [] }) });
});
afterEach(cleanup);

test('manual Compose release has actionable instructions, not removed installers', async () => {
  render(<ClientOcrDevices selectionName="parser" />);
  await waitFor(() => expect(screen.getByText(/docker compose run --rm --no-deps register/)).toBeTruthy());
  expect(screen.queryByText(/Install.ps1|Register.ps1/)).toBeNull();
  expect(fetch).toHaveBeenCalledWith('/v1/client_ocr/devices', expect.objectContaining({ headers: { Authorization: 'test-alice' } }));
});

test('an old account response cannot replace the new account device list', async () => {
  let resolveAlice!: (value: unknown) => void;
  (fetch as jest.Mock).mockImplementationOnce(() => new Promise((resolve) => { resolveAlice = resolve; }));
  const view = render(<ClientOcrDevices selectionName="parser" />);
  (getAuthorization as jest.Mock).mockReturnValue('test-bob');
  view.rerender(<ClientOcrDevices selectionName="parser" />);
  await waitFor(() => expect(screen.getByText(/등록 장치가 없습니다/)).toBeTruthy());
  resolveAlice({ ok: true, json: async () => ({ code: 0, data: [{ id: 'alice-device', engine: 'deepdoc' }] }) });
  await waitFor(() => expect(screen.getByText(/등록 장치가 없습니다/)).toBeTruthy());
  expect(screen.queryByText('연결 확인')).toBeNull();
});
