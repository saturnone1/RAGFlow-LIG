import { fireEvent, render, screen, waitFor } from '@testing-library/react';

const mockSave = jest.fn();
let mockConfigured = false;
let mockFailed = false;
let mockIdentity = 'Bearer public-alice-session';
jest.mock('@/utils/authorization-util', () => ({
  getAuthorization: () => mockIdentity,
}));

jest.mock('@/hooks/use-document-password', () => ({
  useDocumentPassword: () => ({
    configured: mockConfigured,
    loading: false,
    saving: false,
    failed: mockFailed,
    save: mockSave,
  }),
}));
jest.mock('react-i18next', () => {
  const { knowledgeDetails } =
    jest.requireActual('@/locales/ko').default.translation;
  return {
    useTranslation: () => ({
      t: (key: string) => knowledgeDetails.documentPassword[key],
    }),
  };
});

import {
  DocumentPasswordButton,
  DocumentPasswordDialog,
} from './document-password-button';

beforeEach(() => {
  mockIdentity = 'Bearer public-alice-session';
  mockSave.mockReset().mockResolvedValue(true);
  mockConfigured = false;
  mockFailed = false;
});

it('opens an accessible password field, preserves whitespace, and closes after saving', async () => {
  render(<DocumentPasswordButton documentId="document-one" />);
  fireEvent.click(screen.getByRole('button', { name: '문서 비밀번호' }));
  const input = screen.getByLabelText('문서 열기 비밀번호');
  expect(input).toHaveAttribute('type', 'password');
  fireEvent.change(input, { target: { value: '  한글 암호  ' } });
  fireEvent.click(screen.getByRole('button', { name: '저장' }));
  await waitFor(() =>
    expect(mockSave).toHaveBeenCalledWith({ password: '  한글 암호  ' }),
  );
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument(),
  );
  fireEvent.click(screen.getByRole('button', { name: '문서 비밀번호' }));
  expect(screen.getByLabelText('문서 열기 비밀번호')).toHaveValue('');
});

it('clears a saved password without sending an empty replacement value', async () => {
  mockConfigured = true;
  render(<DocumentPasswordButton documentId="document-one" />);
  fireEvent.click(screen.getByRole('button', { name: '문서 비밀번호' }));
  fireEvent.click(screen.getByRole('button', { name: '저장된 암호 삭제' }));
  await waitFor(() => expect(mockSave).toHaveBeenCalledWith({ clear: true }));
});

it('keeps the dialog available after failure without retaining the submitted password', async () => {
  mockSave.mockResolvedValue(false);
  mockFailed = true;
  render(<DocumentPasswordButton documentId="document-one" />);
  fireEvent.click(screen.getByRole('button', { name: '문서 비밀번호' }));
  fireEvent.change(screen.getByLabelText('문서 열기 비밀번호'), {
    target: { value: 'secret' },
  });
  fireEvent.click(screen.getByRole('button', { name: '저장' }));
  await waitFor(() => expect(mockSave).toHaveBeenCalled());
  expect(screen.getByRole('dialog')).toBeInTheDocument();
  expect(screen.getByRole('alert')).toBeInTheDocument();
  expect(screen.getByLabelText('문서 열기 비밀번호')).toHaveValue('');
});

it('does not offer editing while document actions are disabled', () => {
  render(<DocumentPasswordButton documentId="document-one" disabled />);
  expect(screen.getByRole('button', { name: '문서 비밀번호' })).toBeDisabled();
});

it('continues the upload workflow only after saving and lets the parent choose when to close', async () => {
  const onSaved = jest.fn();
  const close = jest.fn();
  render(
    <DocumentPasswordDialog
      documentId="uploaded"
      documentName="한글 문서.pdf"
      parseOnSave
      onSaved={onSaved}
      close={close}
    />,
  );
  expect(screen.getByText('한글 문서.pdf')).toHaveClass('break-words');
  expect(
    screen.queryByRole('button', { name: '저장된 암호 삭제' }),
  ).not.toBeInTheDocument();
  fireEvent.change(screen.getByLabelText('문서 열기 비밀번호'), {
    target: { value: 'password' },
  });
  fireEvent.click(screen.getByRole('button', { name: '저장' }));
  await waitFor(() => expect(onSaved).toHaveBeenCalledTimes(1));
  expect(close).not.toHaveBeenCalled();
});

it('allows deferring an upload password without saving or starting parsing', () => {
  const onSaved = jest.fn();
  const close = jest.fn();
  render(
    <DocumentPasswordDialog
      documentId="uploaded"
      onSaved={onSaved}
      close={close}
    />,
  );
  fireEvent.click(screen.getByRole('button', { name: '나중에 입력' }));
  expect(close).toHaveBeenCalledTimes(1);
  expect(onSaved).not.toHaveBeenCalled();
  expect(mockSave).not.toHaveBeenCalled();
});

it('does not continue parsing if the password save failed', async () => {
  mockSave.mockResolvedValue(false);
  const onSaved = jest.fn();
  render(
    <DocumentPasswordDialog
      documentId="uploaded"
      onSaved={onSaved}
      close={jest.fn()}
    />,
  );
  fireEvent.change(screen.getByLabelText('문서 열기 비밀번호'), {
    target: { value: 'password' },
  });
  fireEvent.click(screen.getByRole('button', { name: '저장' }));
  await waitFor(() => expect(mockSave).toHaveBeenCalled());
  expect(onSaved).not.toHaveBeenCalled();
});

it('clears typed passwords when the visible document or account changes', () => {
  const close = jest.fn();
  const { rerender } = render(
    <DocumentPasswordDialog documentId="first" close={close} />,
  );
  fireEvent.change(screen.getByLabelText('문서 열기 비밀번호'), {
    target: { value: 'first-private-input' },
  });
  rerender(<DocumentPasswordDialog documentId="second" close={close} />);
  expect(screen.getByLabelText('문서 열기 비밀번호')).toHaveValue('');
  fireEvent.change(screen.getByLabelText('문서 열기 비밀번호'), {
    target: { value: 'second-private-input' },
  });
  mockIdentity = 'Bearer public-bob-session';
  rerender(<DocumentPasswordDialog documentId="second" close={close} />);
  expect(screen.getByLabelText('문서 열기 비밀번호')).toHaveValue('');
});
