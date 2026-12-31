import { LLMFactory } from '@/constants/llm';
import { ProviderConfigMap } from './provider-config-map';

const HttpConfig = ProviderConfigMap[LLMFactory.PaddleOCRLocal];

describe('PaddleOCR AIS gateway profile', () => {
  it('clears inactive mappings for AIS and can switch back to standard JSON', () => {
    const values = {
      paddleocr_request_format: 'ais',
      paddleocr_endpoint_mode: 'base',
      paddleocr_input_mode: 'pdf',
      paddleocr_request_template: '{"old":"mapping"}',
      paddleocr_response_pointer: '/old/data',
      paddleocr_response_format: 'paddle',
    };
    const ais = HttpConfig.submitTransform!(values).api_key;
    expect(ais.paddleocr_endpoint_mode).toBe('endpoint');
    expect(ais.paddleocr_request_template).toBe('');
    expect(ais.paddleocr_response_pointer).toBe('');
    expect(ais.paddleocr_response_format).toBe('ais');
    const standard = HttpConfig.submitTransform!({
      ...ais,
      paddleocr_request_format: 'json',
    }).api_key;
    expect(standard.paddleocr_response_format).toBe('paddle');
    expect(HttpConfig.verifyTransform!(values).apiKey).toEqual(ais);
  });
  it('uses the same AIS protocol for checking, saving and reopening both OCR variants', () => {
    for (const algorithm of ['PaddleOCR', 'PaddleOCR-VL']) {
      const values = {
        paddleocr_algorithm: algorithm,
        paddleocr_api_url: 'http://gateway.example/agent/' + algorithm,
        paddleocr_endpoint_mode: 'endpoint',
        paddleocr_request_format: 'ais',
        paddleocr_input_mode: 'pdf',
        paddleocr_response_format: 'paddle',
      };
      const saved = HttpConfig.submitTransform!(values);
      const checked = HttpConfig.verifyTransform!(values);
      expect(checked.apiKey).toEqual(saved.api_key);
      expect(saved.api_key.paddleocr_input_mode).toBe('images');
      expect(saved.api_key.paddleocr_response_format).toBe('ais');
      const reopened = HttpConfig.echoTransform!({
        base_url: saved.base_url,
        api_key_config: saved.api_key,
      } as any);
      expect(reopened.paddleocr_request_format).toBe('ais');
      expect(reopened.paddleocr_response_format).toBe('ais');
      expect(reopened.paddleocr_algorithm).toBe(algorithm);
    }
  });
});
