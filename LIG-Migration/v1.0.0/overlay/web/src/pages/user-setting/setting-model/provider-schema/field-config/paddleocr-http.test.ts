import { LLMFactory } from '@/constants/llm';
import English from '@/locales/en';
import Korean from '@/locales/ko';
import { ProviderConfigMap } from './provider-config-map';
import {
  SavedProviderConfigFields,
  hasUnsavedProviderCredential,
} from '../../instance-card/saved-provider-config';

const HttpConfig = ProviderConfigMap[LLMFactory.PaddleOCRLocal];

describe('PaddleOCR HTTP profile', () => {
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
  it('uses one exact endpoint and instance-specific options for verification and saving', () => {
    const values = {
      instance_name: 'company-ocr',
      paddleocr_api_url:
        'http://gateway.example/ai_infra/llm_api/gateway/agent/PaddleOCR',
      paddleocr_access_token: 'personal-test-token',
      paddleocr_endpoint_mode: 'endpoint',
      paddleocr_algorithm: 'PaddleOCR',
      paddleocr_input_mode: 'images',
      paddleocr_request_format: 'multipart',
      paddleocr_render_dpi: 200,
      paddleocr_request_template: '',
      paddleocr_response_pointer: '',
      paddleocr_response_format: 'paddle',
      paddleocr_file_field: 'file',
    };
    const verify = HttpConfig.verifyTransform!(values);
    const save = HttpConfig.submitTransform!(values);
    expect(verify.baseUrl).toBe(values.paddleocr_api_url);
    expect(save.base_url).toBe(values.paddleocr_api_url);
    expect(verify.apiKey).toEqual(save.api_key);
    expect(verify.modelInfo).toEqual(save.model_info);
    expect(save.model_info).toEqual([
      { model_name: 'PaddleOCR', model_type: ['ocr'], max_tokens: 16384 },
    ]);
    expect(save.api_key).toEqual({
      paddleocr_access_token: 'personal-test-token',
      paddleocr_endpoint_mode: 'endpoint',
      paddleocr_algorithm: 'PaddleOCR',
      paddleocr_input_mode: 'images',
      paddleocr_request_format: 'multipart',
      paddleocr_render_dpi: 200,
      paddleocr_request_template: '',
      paddleocr_response_pointer: '',
      paddleocr_response_format: 'paddle',
      paddleocr_file_field: 'file',
    });
  });

  it('defaults new profiles to exact POST, page PNG and JSON without a made-up token', () => {
    const save = HttpConfig.submitTransform!({
      instance_name: 'my-ocr',
      paddleocr_api_url: 'https://example.test/ocr',
    });
    expect(save.api_key.paddleocr_endpoint_mode).toBe('endpoint');
    expect(save.api_key.paddleocr_input_mode).toBe('images');
    expect(save.api_key.paddleocr_request_format).toBe('json');
    expect(save.api_key.paddleocr_render_dpi).toBe(144);
    expect(save.api_key.paddleocr_response_format).toBe('paddle');
    expect(save.api_key).not.toHaveProperty('paddleocr_access_token');
    expect(hasUnsavedProviderCredential(save.api_key)).toBe(false);
  });

  it('restores all safe HTTP settings without echoing saved credentials', () => {
    const echoed = HttpConfig.echoTransform!({
      base_url: 'https://example.test/ocr',
      api_key_config: {
        paddleocr_endpoint_mode: 'endpoint',
        paddleocr_input_mode: 'images',
        paddleocr_request_format: 'multipart',
        paddleocr_render_dpi: 216,
        paddleocr_algorithm: 'PaddleOCR',
      },
    });
    expect(echoed.paddleocr_access_token).toBe('');
    expect(echoed.paddleocr_render_dpi).toBe(216);
    expect(echoed.paddleocr_request_format).toBe('multipart');
    for (const field of [
      'paddleocr_endpoint_mode',
      'paddleocr_input_mode',
      'paddleocr_request_format',
      'paddleocr_render_dpi',
      'paddleocr_request_template',
      'paddleocr_response_pointer',
      'paddleocr_response_format',
      'paddleocr_file_field',
    ]) {
      expect(SavedProviderConfigFields).toContain(field);
    }
  });

  it('retains the saved base-URL contract when editing an existing plain-token profile', () => {
    const echoed = HttpConfig.echoTransform!({
      base_url: 'http://existing.example:8080',
      api_key_config: {},
    });
    expect(echoed.paddleocr_endpoint_mode).toBe('base');
    expect(echoed.paddleocr_input_mode).toBe('pdf');
  });

  it('provides Korean and English labels and distinguishes the job API', () => {
    for (const label of [
      'paddleocrHttpEndpoint',
      'paddleocrHttpEndpointTip',
      'paddleocrHttpUrlMode',
      'paddleocrHttpInputMode',
      'paddleocrHttpInputModeTip',
      'paddleocrHttpRequestFormat',
      'paddleocrHttpDpi',
      'paddleocrHttpTemplate',
      'paddleocrHttpTemplateTip',
      'paddleocrHttpFileField',
      'paddleocrHttpResponsePointer',
      'paddleocrHttpResponseFormat',
    ]) {
      expect(English.translation.setting).toHaveProperty(label);
      expect(Korean.translation.setting).toHaveProperty(label);
    }
    expect(HttpConfig.title).toContain('HTTP');
    expect(ProviderConfigMap[LLMFactory.PaddleOCR].title).toContain('Jobs');
    expect(Korean.translation.setting.paddleocrHttpTemplateTip).not.toContain(
      '{{',
    );
    expect(English.translation.setting.paddleocrHttpTemplateTip).not.toContain(
      '{{',
    );
  });

  it('round-trips optional envelope mappings without inventing another token', () => {
    const template = { payload: { Image: '{{file_base64}}' } };
    const values = HttpConfig.echoTransform!({
      base_url: 'https://gateway.example/exact',
      api_key_config: {
        paddleocr_request_template: template,
        paddleocr_response_pointer: '/data/output',
        paddleocr_response_format: 'text',
        paddleocr_file_field: 'upload',
      },
    });
    expect(JSON.parse(values.paddleocr_request_template)).toEqual(template);
    const saved = HttpConfig.submitTransform!(values);
    expect(saved.api_key.paddleocr_response_pointer).toBe('/data/output');
    expect(saved.api_key.paddleocr_response_format).toBe('text');
    expect(saved.api_key.paddleocr_file_field).toBe('upload');
    expect(saved.api_key).not.toHaveProperty('paddleocr_access_token');
  });
});
