import { resolvePaddleOcrSelection } from './ocr-selection';
import { normalizeOcrSelection, ocrLabel, isCompanyOcrSelection } from './ocr-policy';

const model = { model_id: '01234567890123456789012345678901', provider_name: 'PaddleOCR', instance_name: 'paddleocr-from-env', name: 'paddleocr-from-env' };

describe('PaddleOCR model selection', () => {
  it('recognizes a managed profile selected by model ID', () => {
    expect(resolvePaddleOcrSelection(model.model_id, [model])).toEqual({ selected: true, managed: true });
  });
  it('recognizes a remote profile without treating it as managed', () => {
    const remote = { ...model, name: 'remote-ocr', instance_name: 'company-ocr' };
    expect(resolvePaddleOcrSelection(remote.model_id, [remote])).toEqual({ selected: true, managed: false });
  });
  it('accepts composite references used by the API', () => {
    expect(resolvePaddleOcrSelection('paddleocr-vl-from-env@paddleocr-vl-from-env@PaddleOCR', []).managed).toBe(true);
  });
  it('does not render PaddleOCR settings for another parser', () => {
    expect(resolvePaddleOcrSelection('DeepDOC', [model]).selected).toBe(false);
  });
  it('does not show shared URL/token fields for private client parsers', () => {
    for (const selection of ['Client-PaddleOCR-VL', 'Client-DeepDOC']) {
      expect(resolvePaddleOcrSelection(selection, [model])).toEqual({ selected: false, managed: false });
    }
  });
});

describe('deployment OCR policy', () => {
  it('defaults company datasets and old DeepDOC settings to personal DeepDOC', () => {
    for (const value of [undefined, '', 'DeepDOC', 'deepdoc']) {
      expect(normalizeOcrSelection(value, true, true)).toBe('Client-DeepDOC');
    }
  });
  it('keeps non-company deployments and explicit choices unchanged', () => {
    expect(normalizeOcrSelection('DeepDOC', false, true)).toBe('DeepDOC');
    for (const value of ['Plain Text', 'Client-PaddleOCR-VL', 'Client-DeepDOC']) {
      expect(normalizeOcrSelection(value, true, true)).toBe(value);
    }
  });
  it('does not offer private OCR for unsupported temporary attachments', () => {
    expect(normalizeOcrSelection('DeepDOC', true, false)).toBe('Plain Text');
    expect(isCompanyOcrSelection('DeepDOC')).toBe(false);
    expect(isCompanyOcrSelection('Docling')).toBe(false);
    expect(isCompanyOcrSelection('Client-DeepDOC')).toBe(true);
  });
  it('labels execution location and text-only extraction explicitly', () => {
    expect(ocrLabel('DeepDOC', true)).toContain('서버');
    expect(ocrLabel('Client-DeepDOC', true)).toBe('내 PC · DeepDOC');
    expect(ocrLabel('Plain Text', true)).toContain('OCR 없음');
    expect(ocrLabel('DeepDOC')).toContain('Server');
    expect(ocrLabel('Client-DeepDOC')).toContain('My PC');
  });
});
