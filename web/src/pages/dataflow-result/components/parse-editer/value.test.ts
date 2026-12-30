import type { ComponentParams } from '../../interface';
import { buildEditorValue } from './value';

function params(key: string, value: unknown): ComponentParams {
  return {
    debug_inputs: {},
    delay_after_error: 0,
    description: '',
    exception_default_value: null,
    exception_goto: null,
    exception_method: null,
    inputs: {},
    field_name: 'text',
    max_retries: 0,
    message_history_window_size: 0,
    persist_logs: false,
    timeout: 0,
    outputs: {
      _created_time: {},
      _elapsed_time: {},
      name: {},
      output_format: { type: 'string', value: key },
      json: { type: 'array', value: '' },
      [key]: { type: 'string', value },
    },
  };
}

describe('buildEditorValue', () => {
  it.each(['text', 'html', 'markdown'])('keeps %s as text', (key) => {
    expect(buildEditorValue(params(key, '한글\ntext'))).toMatchObject({
      key,
      value: '한글\ntext',
    });
  });

  it.each(['json', 'chunks'])('keeps %s records and metadata intact', (key) => {
    const records = [{ text: '문서', page: 12, positions: [1, 2] }];
    expect(buildEditorValue(params(key, records))?.value).toEqual(records);
    expect(
      buildEditorValue(params(key, JSON.stringify(records)))?.value,
    ).toEqual(records);
  });

  it('does not invent a result while outputs are missing', () => {
    expect(buildEditorValue()).toBeUndefined();
    expect(buildEditorValue(params('unknown', 'text'))).toBeUndefined();
  });

  it.each(['{broken', '[null]', '["text"]', '{}'])(
    'rejects invalid array output %s',
    (value) => {
      expect(buildEditorValue(params('json', value))).toBeUndefined();
    },
  );

  it('rejects non-text payloads for the text renderer', () => {
    expect(
      buildEditorValue(params('text', [{ text: 'not text' }])),
    ).toBeUndefined();
  });
});
