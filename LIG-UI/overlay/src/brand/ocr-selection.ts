import type { IAddedModel } from '@/interfaces/database/llm';

type ModelIdentity = Pick<IAddedModel, 'model_id' | 'provider_name' | 'instance_name' | 'name'>;

export function resolvePaddleOcrSelection(selection: unknown, models: ModelIdentity[]) {
  const value = String(selection ?? '');
  if (value === 'Client-PaddleOCR-VL' || value === 'Client-DeepDOC') {
    return { selected: false, managed: false };
  }
  const model = models.find((item) => item.model_id === value || `${item.name}@${item.instance_name}@${item.provider_name}` === value);
  const selected = model ? model.provider_name.toLowerCase() === 'paddleocr' : value.toLowerCase().includes('paddleocr');
  const name = model?.name ?? value.split('@')[0];
  return { selected, managed: selected && ['paddleocr-from-env', 'paddleocr-vl-from-env'].includes(name) };
}
