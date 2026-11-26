import { flatOptions } from './use-get-begin-query';

describe('flatOptions', () => {
  it('preserves variable labels, type, parent, and order', () => {
    const first = {
      value: 'begin@query',
      label: 'Query',
      type: 'string',
      parentLabel: 'Begin',
    };
    const second = {
      value: 'Agent:1@structured',
      label: 'Result',
      type: 'object',
      parentLabel: 'Agent',
    };
    const flattened = flatOptions([
      { options: [first] },
      { options: [] },
      { options: [second] },
    ]);
    expect(flattened).toEqual([first, second]);
    expect(flattened[0]).toBe(first);
    expect(flattened[1].type).toBe('object');
    expect(flatOptions([])).toEqual([]);
  });
});
