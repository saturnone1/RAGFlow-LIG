import { ModelTreeSelect, ModelTypeMap } from '@/components/model-tree-select';
import { useTranslate } from '@/hooks/common-hooks';
import { FieldValues } from 'react-hook-form';

export const EmbeddingSelect = ({
  field,
  disabled = false,
  testId,
  resourceTenantId,
  accessUserId,
}: {
  field: FieldValues;
  disabled?: boolean;
  testId?: string;
  resourceTenantId?: string;
  accessUserId?: string;
}) => {
  const { t } = useTranslate('knowledgeConfiguration');
  const handleChange = (value: string) => field.onChange(value);

  return (
    <div className="space-y-1.5">
      <ModelTreeSelect
        modelTypes={ModelTypeMap.embd_id}
        onChange={handleChange}
        resourceTenantId={resourceTenantId}
        accessUserId={accessUserId}
        disabled={disabled}
        value={field.value}
        placeholder={t('embeddingModelPlaceholder')}
        testId={testId}
      />
    </div>
  );
};
