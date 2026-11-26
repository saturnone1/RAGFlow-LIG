import type { ComponentParams } from '../../interface';
import type { EditorValue } from './interface';

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

export function buildEditorValue(
  params?: ComponentParams,
): EditorValue | undefined {
  if (!params?.outputs) return undefined;
  const key = params.outputs.output_format?.value;
  const output = Object.entries(params.outputs).find(
    ([name]) => name === key,
  )?.[1];
  if (!output) return undefined;
  const value: unknown = output.value;
  const type = typeof output.type === 'string' ? output.type : '';

  if (key === 'text' || key === 'html' || key === 'markdown') {
    return typeof value === 'string' ? { key, type, value, params } : undefined;
  }
  if (key !== 'json' && key !== 'chunks') return undefined;

  let records: unknown = value;
  if (typeof records === 'string') {
    try {
      records = JSON.parse(records);
    } catch {
      return undefined;
    }
  }
  if (!Array.isArray(records) || !records.every(isRecord)) return undefined;
  return { key, type, value: records, params };
}
