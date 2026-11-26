// 공개 fixture 색인의 검색/계정 분리와 서비스 재시작 후 보존을 확인합니다.
import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';

const Root = process.env.LIG_TEST_STATE;
if (!Root || !process.env.LIG_TEST_PROJECT?.startsWith('lig-v1-recovery-')) throw new Error('Select the isolated recovery stack');
const Users = JSON.parse(readFileSync(`${Root}/test-users.json`));
const Fixtures = JSON.parse(readFileSync(`${Root}/pull-ingestion-result.json`)).results;
const Timings = [];
for (const fixture of Fixtures) {
  const path = `http://127.0.0.1:42481/api/v1/datasets/${fixture.dataset}/search`;
  const body = JSON.stringify({ question: `Public recovery ${fixture.engine}`, similarity_threshold: 0, page_size: 10 });
  const started = performance.now();
  const response = await fetch(path, { method: 'POST', headers: { Authorization: `Bearer ${Users[0].token}`, 'Content-Type': 'application/json' }, body });
  const result = await response.json();
  assert.equal(result.code, 0, `Search failed: ${result.message}`);
  assert.ok(result.data.total > 0, 'Indexed public OCR fixture is not searchable');
  assert.ok(JSON.stringify(result.data).includes('Public recovery'));
  Timings.push({ engine: fixture.engine, milliseconds: Math.round(performance.now() - started), total: result.data.total });
  const denied = await fetch(path, { method: 'POST', headers: { Authorization: `Bearer ${Users[1].token}`, 'Content-Type': 'application/json' }, body });
  assert.notEqual((await denied.json()).code, 0, 'Private search leaked to another account');
  const password = await fetch(`http://127.0.0.1:42481/v1/document_password/${fixture.document}`, { headers: { Authorization: `Bearer ${Users[0].token}` } });
  assert.equal((await password.json()).data.configured, true);
}
writeFileSync(`${Root}/search-recovery-result.json`, JSON.stringify({ afterRestart: process.argv.includes('--after-restart'),
  privateSearchIsolation: true, realModelInference: false, timings: Timings }, null, 2));
console.log(`PASS: fixture search, private scope and password state. ${JSON.stringify(Timings)}`);
