import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { useDocumentPassword } from '@/hooks/use-document-password';
import { LockKeyhole } from 'lucide-react';
import { getAuthorization } from '@/utils/authorization-util';
import { useEffect, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

export function DocumentPasswordDialog({
  documentId,
  close,
  documentName,
  parseOnSave,
  onSaved,
}: {
  documentId: string;
  close: () => void;
  documentName?: string;
  parseOnSave?: boolean;
  onSaved?: () => void;
}) {
  const { i18n } = useTranslation();
  const ko = (i18n.resolvedLanguage ?? i18n.language).startsWith('ko');
  const { configured, loading, saving, failed, save } =
    useDocumentPassword(documentId);
  const [password, setPassword] = useState('');
  const identity = getAuthorization();
  useEffect(() => {
    setPassword('');
  }, [documentId, identity]);
  const inputId = useId();
  const formId = useId();
  const busy = loading || saving;
  const submit = async (clear: boolean) => {
    const value = clear ? { clear: true as const } : { password };
    setPassword('');
    if (await save(value)) {
      if (onSaved && !clear) onSaved();
      else close();
    }
  };
  const handleOpenChange = (open: boolean) => {
    if (!open && !saving) close();
  };
  const handleSubmit = (event: React.FormEvent) => {
    event.preventDefault();
    void submit(false);
  };
  const handleClear = () => {
    void submit(true);
  };
  const handlePasswordChange = (event: React.ChangeEvent<HTMLInputElement>) =>
    setPassword(event.target.value);

  return (
    <Dialog open onOpenChange={handleOpenChange}>
      <DialogContent className="sm:max-w-[440px]">
        <DialogHeader>
          <DialogTitle>{ko ? '문서 비밀번호' : 'Document password'}</DialogTitle>
          <DialogDescription>
            {parseOnSave
              ? ko
                ? '암호를 저장한 뒤 이 문서의 파싱을 시작합니다. 암호가 맞는지는 파싱 단계에서 검증하며 원본은 유지합니다.'
                : 'Save the password to start parsing this document. Parsing verifies the password; the original is preserved.'
              : ko
                ? '일반 문서 열기 비밀번호를 저장합니다. 원본 파일은 유지되며, 저장 후 문서 파싱을 다시 시작하세요.'
                : 'Save the standard Document opening password. The original file is preserved. Restart parsing after saving.'}
          </DialogDescription>
          {documentName && (
            <p className="break-words text-sm text-text-secondary">
              {documentName}
            </p>
          )}
        </DialogHeader>
        <form id={formId} onSubmit={handleSubmit} className="space-y-3">
          <p role="status">
            {loading
              ? ko
                ? '확인 중…'
                : 'Checking…'
              : configured
                ? ko
                  ? '비밀번호가 저장되어 있습니다. 변경할 때만 새로 입력하세요.'
                  : 'A password is saved. Enter a new value only to replace it.'
                : ko
                  ? '저장된 비밀번호 없음'
                  : 'No saved password'}
          </p>
          <label htmlFor={inputId}>
            {ko ? '문서 열기 비밀번호' : 'Document opening password'}
          </label>
          <Input
            id={inputId}
            type="password"
            autoComplete="new-password"
            value={password}
            disabled={busy}
            onChange={handlePasswordChange}
          />
          {failed && (
            <p role="alert">
              {ko
                ? '처리하지 못했습니다. 문서 권한과 서버 상태를 확인한 뒤 다시 시도하세요.'
                : 'The request failed. Check document access and server status, then try again.'}
            </p>
          )}
        </form>
        <DialogFooter>
          {!onSaved && (
            <Button
              variant="outline"
              disabled={busy || !configured}
              onClick={handleClear}
            >
              {ko ? '저장된 암호 삭제' : 'Clear saved password'}
            </Button>
          )}
          <Button variant="outline" disabled={saving} onClick={close}>
            {onSaved
              ? ko
                ? '나중에 입력'
                : 'Enter later'
              : ko
                ? '취소'
                : 'Cancel'}
          </Button>
          <Button
            type="submit"
            form={formId}
            disabled={busy || password.length === 0}
            loading={saving}
          >
            {ko ? '저장' : 'Save'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function DocumentPasswordButton({
  documentId,
  disabled,
}: {
  documentId: string;
  disabled?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const { i18n } = useTranslation();
  const label = (i18n.resolvedLanguage ?? i18n.language).startsWith('ko')
    ? '문서 비밀번호'
    : 'Document password';
  const handleOpen = () => setOpen(true);
  const handleClose = () => setOpen(false);
  return (
    <>
      <Button
        size="icon-xs"
        variant="ghost"
        disabled={disabled}
        title={label}
        aria-label={label}
        onClick={handleOpen}
      >
        <LockKeyhole className="size-[1em]" />
      </Button>
      {open && (
        <DocumentPasswordDialog documentId={documentId} close={handleClose} />
      )}
    </>
  );
}
