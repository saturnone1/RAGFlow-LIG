import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { readFileSync, writeFileSync } from 'node:fs';

const Root = 'F:/LIG-RAGFlow-Migration/v1.0.0';
const read = (name) => readFileSync(`${Root}/${name}`, 'utf8');
const baseline = (read('type-check-baseline.log').match(/error TS\d+/g) ?? []).length;
assert.equal(baseline, 63);
const typecheck = read('type-check-ts-final-20261115.log');
assert.match(typecheck, /tsc --noEmit/);
assert.doesNotMatch(typecheck, /error TS\d+/);
const tests = JSON.parse(read('ts-fix-tests-20261115.json'));
assert.equal(tests.success, true);
assert.equal(tests.numFailedTests, 0);
assert.match(read('ts-fix-build-20261115.log'), /built in/);
assert.equal(read('ts-fix-lint.log').trim(), '');
const image = 'lig/ragflow-ui:v1.0.0-migration.20261115-ts1';
const imageId = execFileSync('docker', ['image', 'inspect', image, '--format', '{{.Id}}'], { encoding: 'utf8' }).trim();
for (const service of ['api', 'admin', 'web', 'worker']) {
  assert.equal(execFileSync('docker', ['inspect', `lig-v1-migration-${service}-1`, '--format', '{{.Image}}'], { encoding: 'utf8' }).trim(), imageId);
}
const html = await fetch('http://127.0.0.1:42481').then((response) => {
  assert.equal(response.status, 200);
  return response.text();
});
assert.match(html, /LIG AI Knowledge Hub/);
const localHtml = read('work/web/dist/index.html');
const scripts = [...localHtml.matchAll(/src="([^\"]+\.js)"/g)].map((match) => match[1]);
assert.ok(scripts.length > 0);
for (const path of scripts) {
  assert.ok(html.includes(path), 'The served page must reference the newly built assets');
  const response = await fetch(new URL(path, 'http://127.0.0.1:42481'));
  assert.equal(response.status, 200);
  await response.arrayBuffer();
}
const api = JSON.parse(read('api-test-result.json'));
assert.equal(api.private_dataset_isolation, true);
assert.equal(api.team_read_only, true);
const mcp = JSON.parse(read('mcp-account-switch-result.json'));
assert.equal(mcp.cross_account_leak, false);
const report = {
  reviewed_at: new Date().toISOString(),
  scope: 'isolated-v1.0.0-not-promoted',
  image, image_id: imageId,
  typescript: { official_baseline_errors: baseline, current_errors: 0, checks_relaxed: false },
  frontend_tests: { suites: tests.numPassedTestSuites, passed: tests.numPassedTests, failed: tests.numFailedTests },
  production_build: 'passed', changed_scope_lint: 'passed',
  hash_pinned_patches: JSON.parse(readFileSync(new URL('./targets.json', import.meta.url))).length,
  served_frontend_assets: scripts,
  integration: { api, mcp_account_switch: mcp },
  real_model_inference: false,
  original_production_replaced: false,
  build_warnings: ['Large output chunks', 'pdfjs-dist eval', 'Redundant Tailwind line-clamp plugin'],
  release_gates: ['Company k3s and real personal OCR/model deployment remain untested in this review'],
};
writeFileSync(new URL('./typescript-review-20261115.json', import.meta.url), JSON.stringify(report, null, 2) + '\n');
console.log(`PASS: TypeScript ${baseline} -> 0; ${tests.numPassedTests} tests; built assets served by the isolated stack.`);
