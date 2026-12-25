import { render, screen } from '@testing-library/react';
import { formatDate } from '@/utils/date';
import DocumentHeader from './document-header';

jest.mock('@/utils/file-util', () => ({ formatBytes: () => '1 KB' }));

jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

it('uses the same epoch as the file table, not the timezone-less UTC display string', () => {
  const epoch = Date.parse('2026-11-24T12:44:41Z');
  render(
    <DocumentHeader
      name="public.md"
      size={1024}
      create_date="2026-11-24 12:44:41"
      create_time={epoch}
    />,
  );
  expect(screen.getByText(formatDate(epoch))).toBeInTheDocument();
});

it('formats the timezone-bearing timestamp from an agent log when no epoch is provided', () => {
  const iso = '2026-11-24T12:44:41Z';
  render(<DocumentHeader name="public.md" size={1024} create_date={iso} />);
  expect(screen.getByText(formatDate(Date.parse(iso)))).toBeInTheDocument();
});
