import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import { Button } from '@/components/ui/button';
import message from '@/components/ui/message';
import { useApplyDatasetParserConfig } from '@/hooks/use-apply-dataset-parser-config';
import { useRef } from 'react';
import { useTranslation } from 'react-i18next';

type ApplyParserConfigDialogProps = {
  datasetId: string;
  // What the operator tabs started from, in the shape the configuration is
  // stored in. The applied diff is computed on write, so the values have to
  // travel with the request: without them a switch the form filled in as "off"
  // reads as one the user turned off.
  parserConfigDefaults?: Record<string, any>;
  open: boolean;
  onOpenChange: (open: boolean) => void;
};

export function ApplyParserConfigDialog({
  datasetId,
  parserConfigDefaults,
  open,
  onOpenChange,
}: ApplyParserConfigDialogProps) {
  const { t } = useTranslation();
  const { mutateAsync, isPending, error, reset } =
    useApplyDatasetParserConfig(datasetId);
  const cancelRef = useRef<HTMLButtonElement>(null);

  const handleCancel = () => {
    if (isPending) {
      return;
    }
    reset();
    onOpenChange(false);
  };

  const handleApply = async () => {
    if (isPending) {
      return;
    }
    try {
      await mutateAsync(parserConfigDefaults);
      message.success(t('knowledgeConfiguration.parserSettingsApplied'));
      onOpenChange(false);
    } catch {
      // Keep the dialog open so Yes can retry the operation.
    }
  };

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen) handleCancel();
  };
  const handleOpenAutoFocus = (event: Event) => {
    event.preventDefault();
    cancelRef.current?.focus();
  };

  return (
    <AlertDialog open={open} onOpenChange={handleOpenChange}>
      <AlertDialogContent onOpenAutoFocus={handleOpenAutoFocus}>
        <AlertDialogHeader>
          <AlertDialogTitle>
            {t('knowledgeConfiguration.applyParserSettingsTitle')}
          </AlertDialogTitle>
          <AlertDialogDescription>
            {t('knowledgeConfiguration.parserSettingsChangeWarning')}
          </AlertDialogDescription>
        </AlertDialogHeader>
        {error && (
          <p role="alert" className="text-state-error text-sm">
            {t('knowledgeConfiguration.parserSettingsApplyFailed')}{' '}
            {error.message}
          </p>
        )}
        <AlertDialogFooter>
          <Button variant="outline" onClick={handleApply} disabled={isPending}>
            {t('common.yes')}
          </Button>
          <Button ref={cancelRef} onClick={handleCancel} disabled={isPending}>
            {t('common.no')}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
