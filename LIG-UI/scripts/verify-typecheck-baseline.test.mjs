import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

test('missing npm fails both snapshot and check', () => {
  const directory = mkdtempSync(join(tmpdir(), 'lig-typecheck-'));
  try {
    const baseline = join(directory, 'baseline.json');
    writeFileSync(baseline, '[]');
    for (const mode of ['snapshot', 'check']) {
      const result = spawnSync(process.execPath, [fileURLToPath(new URL('./verify-typecheck-baseline.mjs', import.meta.url)), mode, baseline], {
        env: { ...process.env, PATH: directory }, encoding: 'utf8',
      });
      assert.notEqual(result.status, 0);
      assert.match(result.stderr, /did not execute/);
    }
  } finally {
    rmSync(directory, { recursive: true });
  }
});
