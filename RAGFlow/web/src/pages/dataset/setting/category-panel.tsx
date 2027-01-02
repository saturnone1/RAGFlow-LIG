/*
 *  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
 *
 *  Licensed under the Apache License, Version 2.0 (the "License");
 *  you may not use this file except in compliance with the License.
 *  You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 *  Unless required by applicable law or agreed to in writing, software
 *  distributed under the License is distributed on an "AS IS" BASIS,
 *  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 *  See the License for the specific language governing permissions and
 *  limitations under the License.
 */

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
