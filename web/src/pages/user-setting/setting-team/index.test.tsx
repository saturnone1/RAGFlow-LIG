import { render, screen } from '@testing-library/react';
import UserSettingTeam from './index';

const mockMembers = Array.from({ length: 50 }, (_, i) => ({
  user_id: `u${i}`,
  nickname: `member-${i}`,
  email: `member-${i}@example.com`,
  avatar: '',
  update_date: '2026-01-01 00:00:00',
  role: 'normal',
  status: 'active',
}));

jest.mock('react-i18next', () => ({
  initReactI18next: { type: '3rdParty', init: () => undefined },
  useTranslation: () => ({
    t: (key: string) => key,
    i18n: { language: 'ko' },
  }),
}));
jest.mock('@/hooks/use-user-setting-request', () => ({
  useFetchTenantInfo: () => ({ data: { tenant_id: 't1' } }),
  useListTenantUser: () => ({ data: mockMembers, loading: false }),
  useListTenant: () => ({ data: [], loading: false }),
  useFetchUserInfo: () => ({ data: { nickname: 'owner' } }),
}));
jest.mock('./hooks', () => ({
  useAddUser: () => ({
    addingTenantModalVisible: false,
    hideAddingTenantModal: jest.fn(),
    showAddingTenantModal: jest.fn(),
    handleAddUserOk: jest.fn(),
  }),
  useHandleDeleteUser: () => ({ deleteTenantUser: jest.fn() }),
  useHandleAgreeTenant: () => ({ handleAgree: jest.fn() }),
  useHandleQuitUser: () => ({ handleQuitTenantUser: jest.fn() }),
}));
jest.mock('@/components/spotlight', () => () => null);
jest.mock('@/components/confirm-delete-dialog', () => ({
  ConfirmDeleteDialog: ({ children }: any) => <>{children}</>,
  ConfirmDeleteDialogNode: () => null,
}));
jest.mock('@/components/ragflow-avatar', () => ({
  RAGFlowAvatar: () => null,
}));

describe('team settings page with many members', () => {
  it('keeps every member inside a bounded, vertically scrollable container', () => {
    render(<UserSettingTeam />);

    const scroll = screen.getByTestId('team-scroll-container');
    expect(scroll.className).toContain('overflow-y-auto');
    expect(scroll.className).toContain('min-h-0');
    expect(scroll.className).toContain('flex-1');
    expect(scroll.textContent).toContain('member-0@example.com');
    expect(scroll.textContent).toContain('member-49@example.com');

    // every ancestor up to the frame must be able to shrink, otherwise the
    // scroll container grows with its content and the page is clipped.
    const frame = scroll.parentElement as HTMLElement;
    expect(frame.className).toContain('min-h-0');
    expect(frame.className).toContain('overflow-hidden');
    expect(frame.className).toContain('flex-col');
  });
});
