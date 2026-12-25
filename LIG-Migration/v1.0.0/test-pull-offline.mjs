// 개인 PC 대기가 유일한 worker 슬롯을 막지 않으며 취소 뒤 작업이 되살아나지 않는지 확인합니다.
import assert from 'node:assert/strict';
import { randomBytes } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
const Root = process.env.LIG_TEST_STATE;
if (!Root || !process.env.LIG_TEST_PROJECT?.startsWith('lig-v1-recovery-')) throw new Error('Select the isolated recovery stack');
const User = JSON.parse(readFileSync(`${Root}/test-users.json`))[0];
const Fixtures = JSON.parse(readFileSync(`${Root}/pull-ingestion-result.json`)).results;
const Offline = Fixtures.find(row => row.engine === 'deepdoc');
const Ready = Fixtures.find(row => row.engine === 'paddleocr-vl');
async function request(method, path, body, headers = {}) {
  const response = await fetch(`http://127.0.0.1:42481${path}`, { method, headers: {
    Authorization: `Bearer ${User.token}`, 'Content-Type': 'application/json', ...headers,
  }, body: body === undefined ? undefined : JSON.stringify(body) });
  const result = await response.json();
  assert.equal(result.code, 0, `${method} ${path}: ${result.message}`);
  return result.data;
}
const offlineInstance = randomBytes(16).toString('hex');
const readyInstance = randomBytes(16).toString('hex');
await request('POST', '/v1/client_ocr/devices', { engine: 'deepdoc', instance_id: offlineInstance, name: 'Offline fixture', ready: false });
await request('POST', '/v1/client_ocr/devices', { engine: 'paddleocr-vl', instance_id: readyInstance, name: 'Online fixture', ready: true });
await request('PUT', `/api/v1/datasets/${Offline.dataset}`, { parser_config: {
  'Parser:HipSignsRhyme': { pdf: { parse_method: 'client-deepdoc' } },
  'GeneralChunker:SixApplesFall': { chunk_token_size: 256, delimiters: ['\n'] },
} });
await request('POST', `/api/v1/datasets/${Offline.dataset}/documents/apply-parser-config`, {});
await request('POST', '/api/v1/documents/ingest', { doc_ids: [Offline.document], run: '1', delete: true, apply_kb: true });
// The next job must still be accepted by the single worker while the PC above is offline.
await request('POST', '/api/v1/documents/ingest', { doc_ids: [Ready.document], run: '1', delete: true, apply_kb: true });
const claimID = randomBytes(16).toString('hex');
let job;
for (let attempt = 0; attempt < 90; attempt++) {
  job = await request('POST', '/v1/client_ocr/devices/paddleocr-vl/claim', { instance_id: readyInstance, claim_id: claimID });
  if (job) break;
  if (attempt % 20 === 0) await request('POST', '/v1/client_ocr/devices/paddleocr-vl/heartbeat', { instance_id: readyInstance, ready: true });
  await new Promise(resolve => setTimeout(resolve, 1000));
}
assert.ok(job, 'The offline PC occupied the sole worker slot');
const marker = 'Public recovery paddleocr-vl knowledge fixture. Online client continued while another PC was offline.';
await request('PUT', job.result_path, { protocol: 2, items: [{ doc_type_kwd: 'text', text: marker, page_number: 1 }] },
  { 'X-OCR-Instance': readyInstance, 'X-OCR-Lease': job.lease });
let complete = false;
for (let attempt = 0; attempt < 90; attempt++) {
  const chunks = await request('GET', `/api/v1/datasets/${Ready.dataset}/documents/${Ready.document}/chunks?page_size=100`);
  if (JSON.stringify(chunks).includes('Online client continued')) { complete = true; break; }
  await new Promise(resolve => setTimeout(resolve, 1000));
}
assert.ok(complete, 'Online client result was not indexed while the other client was offline');
const pending = await request('GET', `/api/v1/datasets/${Offline.dataset}/documents`);
assert.equal(pending.docs.find(row => row.id === Offline.document).ingestion_status, 'RUNNING', 'Offline work must remain nonterminal');
await request('POST', `/api/v1/datasets/${Offline.dataset}/documents/stop`, { document_ids: [Offline.document] });
await request('POST', '/v1/client_ocr/devices/deepdoc/heartbeat', { instance_id: offlineInstance, ready: true });
const cancelled = await request('POST', '/v1/client_ocr/devices/deepdoc/claim', { instance_id: offlineInstance, claim_id: randomBytes(16).toString('hex') });
assert.equal(cancelled, null, 'Cancelled work was handed to a reconnected personal PC');
let stopped = false;
for (let attempt = 0; attempt < 90; attempt++) {
  const documents = await request('GET', `/api/v1/datasets/${Offline.dataset}/documents`);
  if (documents.docs.find(row => row.id === Offline.document)?.ingestion_status === 'STOPPED') { stopped = true; break; }
  await new Promise(resolve => setTimeout(resolve, 1000));
}
assert.ok(stopped, 'Stopped OCR work did not reach its terminal state');
for (const [engine, instance] of [['deepdoc', offlineInstance], ['paddleocr-vl', readyInstance]]) {
  await request('POST', `/v1/client_ocr/devices/${engine}/disconnect`, { instance_id: instance });
}
writeFileSync(`${Root}/pull-offline-result.json`, JSON.stringify({ singleWorkerNotBlocked: true,
  otherEngineIndexed: true, cancelledNotReclaimed: true, stopped: true, realModelInference: false }, null, 2));
console.log('PASS: offline PC releases the only worker; another engine indexes; cancelled work is not reclaimed.');
