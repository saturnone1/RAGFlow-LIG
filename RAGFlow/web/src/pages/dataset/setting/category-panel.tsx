import SvgIcon from '@/components/svg-icon';
import { useSelectParserList } from '@/hooks/use-user-setting-request';
import DOMPurify from 'dompurify';
import camelCase from 'lodash/camelCase';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';

// The Go pipeline catalog uses 'general' as the id of the parser whose
// description lives under the 'naive' locale key.
const DescriptionKeyMap: Record<string, string> = {
  general: 'naive',
};

const CategoryPanel = ({ chunkMethod }: { chunkMethod: string }) => {
  const parserList = useSelectParserList();
  const { t } = useTranslation();

  const item = useMemo(() => {
    const item = parserList.find((x) => x.value === chunkMethod);
    if (item) {
      const descriptionKey = DescriptionKeyMap[item.value] ?? item.value;
      return {
        title: item.label,
        // Methods without a description entry get an empty string, so the
        // empty placeholder below is still shown for them.
        description: t(`knowledgeConfiguration.${camelCase(descriptionKey)}`, {
          defaultValue: '',
        }),
      };
    }
    return { title: '', description: '' };
  }, [parserList, chunkMethod, t]);

  const hasDescription = item.description.trim().length > 0;

  return (
    <div>
      {hasDescription ? (
        <>
          <h5 className="font-semibold text-base mt-0 mb-1">
            {`"${item.title}" ${t('knowledgeConfiguration.methodTitle')}`}
          </h5>
          <p
            className="[&_ul]:list-disc [&_ol]:list-decimal [&_:is(ul,ol)]:pl-8"
            dangerouslySetInnerHTML={{
              __html: DOMPurify.sanitize(item.description),
            }}
          ></p>
        </>
      ) : (
        <div className="flex flex-col items-center justify-center py-8">
          <p className="text-text-secondary mb-4">
            {t('knowledgeConfiguration.methodEmpty')}
          </p>
          <SvgIcon name={'chunk-method/chunk-empty'} width={'100%'}></SvgIcon>
        </div>
      )}
    </div>
  );
};

export default CategoryPanel;
