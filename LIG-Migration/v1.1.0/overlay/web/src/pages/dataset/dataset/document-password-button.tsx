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
  const { t } = useTranslation('translation', {
    keyPrefix: 'knowledgeDetails.documentPassword',
  });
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
          <DialogTitle>{t('title')}</DialogTitle>
          <DialogDescription>
            {parseOnSave ? t('parseDescription') : t('saveDescription')}
          </DialogDescription>
          {documentName && (
            <p className="break-words text-sm text-text-secondary">
              {documentName}
            </p>
          )}
        </DialogHeader>
        <form id={formId} onSubmit={handleSubmit} className="space-y-3">
          <p role="status">
            {loading ? t('checking') : configured ? t('saved') : t('notSaved')}
          </p>
          <label htmlFor={inputId}>{t('openingPassword')}</label>
          <Input
            id={inputId}
            type="password"
            autoComplete="new-password"
            value={password}
            disabled={busy}
            onChange={handlePasswordChange}
          />
          {failed && <p role="alert">{t('failed')}</p>}
        </form>
        <DialogFooter>
          {!onSaved && (
            <Button
              variant="outline"
              disabled={busy || !configured}
              onClick={handleClear}
            >
              {t('clear')}
            </Button>
          )}
          <Button variant="outline" disabled={saving} onClick={close}>
            {onSaved ? t('enterLater') : t('cancel')}
          </Button>
          <Button
            type="submit"
            form={formId}
            disabled={busy || password.length === 0}
            loading={saving}
          >
            {t('save')}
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
  const { t } = useTranslation('translation', {
    keyPrefix: 'knowledgeDetails.documentPassword',
  });
  const label = t('title');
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
