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

import message from '@/components/ui/message';
import { Spin } from '@/components/ui/spin';
import request from '@/utils/next-request';
import { decodeBlobText } from '@/utils/file-util';
import classNames from 'classnames';
import { useCallback, useEffect, useState } from 'react';

// Business errors come back as HTTP 200 JSON bodies (e.g.
// {"code":102,"message":"document not found"}). Detect that shape and
// surface the message instead of painting raw JSON as file content.
const extractBusinessError = (text: string): string | null => {
  try {
    const parsed = JSON.parse(text) as {
      code?: unknown;
      message?: unknown;
    };
    if (
      parsed &&
      typeof parsed === 'object' &&
      typeof parsed.code === 'number' &&
      parsed.code !== 0 &&
      typeof parsed.message === 'string'
    ) {
      return parsed.message;
    }
  } catch {
    // Plain text document content.
  }
  return null;
};

type TxtPreviewerProps = { className?: string; url: string };
export const TxtPreviewer = ({ className, url }: TxtPreviewerProps) => {
  const [loading, setLoading] = useState(false);
  const [data, setData] = useState<string>('');

  const fetchTxt = useCallback(
    async (signal: AbortSignal) => {
      setLoading(true);
      setData('');
      try {
        const res = await request(url, {
          method: 'GET',
          responseType: 'blob',
          signal,
        });
        // Handles UTF-8/UTF-16 (BOM) as well as GB2312/GBK files
        const text = await decodeBlobText(res.data);
        if (signal.aborted) return;
        const businessError = extractBusinessError(text);
        if (businessError) {
          message.error(businessError);
          setData('');
          setLoading(false);
          return;
        }
        setData(text);
      } catch {
        if (!signal.aborted) message.error('Failed to load file');
      } finally {
        if (!signal.aborted) setLoading(false);
      }
    },
    [url],
  );
  useEffect(() => {
    const controller = new AbortController();
    if (url) {
      void fetchTxt(controller.signal);
    } else {
      setLoading(false);
      setData('');
    }
    return () => controller.abort();
  }, [url, fetchTxt]);
  return (
    <div
      className={classNames(
        'relative w-full h-full p-4 overflow-auto bg-background-paper border border-border-normal rounded-md',
        className,
      )}
    >
      {loading && (
        <div className="absolute inset-0 flex items-center justify-center">
          <Spin />
        </div>
      )}

      {!loading && <pre className="whitespace-pre-wrap p-2 ">{data}</pre>}
    </div>
  );
};
