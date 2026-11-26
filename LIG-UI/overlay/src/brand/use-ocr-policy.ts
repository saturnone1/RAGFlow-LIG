import { useQuery } from '@tanstack/react-query';
import type { OcrPolicy } from './ocr-policy';

export function useOcrPolicy() {
  return useQuery<OcrPolicy>({
    queryKey: ['lig-ocr-policy'],
    queryFn: async () => {
      const response = await fetch('/v1/client_ocr/policy', { cache: 'no-store' });
      if (!response.ok) throw new Error('OCR policy unavailable');
      const body = await response.json();
      if (body.code !== 0 || typeof body.data?.client_only !== 'boolean') throw new Error('Invalid OCR policy');
      return body.data;
    },
    staleTime: 0,
  });
}
