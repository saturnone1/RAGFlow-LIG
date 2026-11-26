export type OcrPolicy = { client_only: boolean; default_parser: string };

export function normalizeOcrSelection(value: string | undefined, clientOnly: boolean, allowClient: boolean) {
  if (clientOnly && (!value || value.toLowerCase() === 'deepdoc')) {
    return allowClient ? 'Client-DeepDOC' : 'Plain Text';
  }
  return value;
}

export function ocrLabel(value: string, korean = false) {
  const labels: Record<string, [string, string]> = {
    DeepDOC: ['서버 · DeepDOC (서버에서 OCR 실행)', 'Server · DeepDOC (server OCR)'],
    'Plain Text': ['서버 · 텍스트 추출 (OCR 없음)', 'Server · Text extraction (no OCR)'],
    'Client-DeepDOC': ['내 PC · DeepDOC', 'My PC · DeepDOC'],
    'Client-PaddleOCR-VL': ['내 PC · PaddleOCR-VL', 'My PC · PaddleOCR-VL'],
  };
  return labels[value]?.[korean ? 0 : 1] ?? value;
}

export function isCompanyOcrSelection(value: string) {
  return ['Client-DeepDOC', 'Client-PaddleOCR-VL', 'Plain Text', 'plaintext'].includes(value);
}
