// 실제 API 저장 → 기존 문서에 적용 → 별도 worker의 protocol 2 실행을 확인합니다.
import assert from 'node:assert/strict';
import { randomBytes } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
const Root = process.env.LIG_TEST_STATE;
if (!Root || !process.env.LIG_TEST_PROJECT?.startsWith('lig-v1-recovery-')) throw new Error('Select the isolated recovery stack');
const User = JSON.parse(readFileSync(`${Root}/test-users.json`))[0];
const Fixture = JSON.parse(readFileSync(`${Root}/pull-ingestion-result.json`)).results.find(row => row.engine === 'deepdoc');
const Origin = 'http://127.0.0.1:42481';
async function request(method, path, body, headers = {}) {
  const response = await fetch(`${Origin}${path}`, { method, headers: {
    Authorization: `Bearer ${User.token}`, 'Content-Type': 'application/json', ...headers,
  }, body: body === undefined ? undefined : JSON.stringify(body) });
  const result = await response.json();
  assert.equal(result.code, 0, `${method} ${path}: ${result.message}`);
  return result.data;
}
const instance = randomBytes(16).toString('hex');
const enrollment = { engine: 'paddleocr-vl', instance_id: instance, name: 'Settings propagation fixture', ready: true };
// 동일 등록의 병렬 재시도도 현재 instance를 유지해야 합니다.
await Promise.all([request('POST', '/v1/client_ocr/devices', enrollment), request('POST', '/v1/client_ocr/devices', enrollment)]);
await request('PUT', `/api/v1/datasets/${Fixture.dataset}`, { parser_config: {
  'Parser:HipSignsRhyme': { pdf: { parse_method: 'client-paddleocr-vl' } },
  'GeneralChunker:SixApplesFall': { chunk_token_size: 256, delimiters: ['\n'] },
} });
const saved = await request('GET', `/api/v1/datasets/${Fixture.dataset}`);
assert.equal(saved.parser_config['Parser:HipSignsRhyme'].pdf.parse_method, 'client-paddleocr-vl');
await request('POST', `/api/v1/datasets/${Fixture.dataset}/documents/apply-parser-config`, {});
await request('POST', '/api/v1/documents/ingest', { doc_ids: [Fixture.document], run: '1', delete: true, apply_kb: true });
const claimID = randomBytes(16).toString('hex');
let job;
for (let attempt = 0; attempt < 90; attempt++) {
  job = await request('POST', '/v1/client_ocr/devices/paddleocr-vl/claim', { instance_id: instance, claim_id: claimID });
  if (job) break;
  if (attempt % 20 === 0) await request('POST', '/v1/client_ocr/devices/paddleocr-vl/heartbeat', { instance_id: instance, ready: true });
  await new Promise(resolve => setTimeout(resolve, 1000));
}
assert.ok(job, 'Worker did not read the newly saved parser without a container restart');
assert.equal(job.engine, 'paddleocr-vl');
const marker = 'Public recovery deepdoc knowledge fixture. Settings propagation is immediate.';
await request('PUT', job.result_path, { protocol: 2, items: [{ doc_type_kwd: 'text', text: marker, page_number: 1 }] },
  { 'X-OCR-Instance': instance, 'X-OCR-Lease': job.lease });
let completed = false;
for (let attempt = 0; attempt < 90; attempt++) {
  const chunks = await request('GET', `/api/v1/datasets/${Fixture.dataset}/documents/${Fixture.document}/chunks?page_size=100`);
  if (JSON.stringify(chunks).includes('Settings propagation is immediate')) { completed = true; break; }
  await new Promise(resolve => setTimeout(resolve, 1000));
}
assert.ok(completed, 'New parser result did not reach the existing document index');
await request('POST', '/v1/client_ocr/devices/paddleocr-vl/disconnect', { instance_id: instance });
writeFileSync(`${Root}/settings-propagation-result.json`, JSON.stringify({ apiReadAfterWrite: true,
  workerUsesSavedParser: true, parallelEnrollment: true, containerRestartRequired: false, realModelInference: false }, null, 2));
console.log('PASS: saved parser reached an existing document and separate worker; no container restart, parallel protocol 2 registration.');
