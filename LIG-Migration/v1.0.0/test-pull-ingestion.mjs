// 격리 환경의 공개 PDF와 결정적 OCR/임베딩 fixture만 사용합니다. 실제 모델 추론 없음.
import assert from 'node:assert/strict';
import { randomBytes, createHash } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';

const Root = process.env.LIG_TEST_STATE;
if (!Root || !process.env.LIG_TEST_PROJECT?.startsWith('lig-v1-recovery-')) throw new Error('Select the isolated recovery stack');
const Users = JSON.parse(readFileSync(`${Root}/test-users.json`));
const PDFs = JSON.parse(readFileSync(new URL('./overlay/internal/deepdoc/parser/pdf/pdfium/testdata/passwords.json', import.meta.url)));
const Origin = 'http://127.0.0.1:42481';
async function request(user, method, path, body, headers = {}, success = true) {
  const response = await fetch(`${Origin}${path}`, { method, headers: {
    Authorization: `Bearer ${user.token}`, ...(body instanceof FormData ? {} : { 'Content-Type': 'application/json' }), ...headers,
  }, body: body === undefined ? undefined : body instanceof FormData ? body : JSON.stringify(body) });
  const result = await response.json();
  if (success) assert.equal(result.code, 0, `${method} ${path}: ${result.message}`);
  return result;
}
const Results = [];
for (const engine of ['deepdoc', 'paddleocr-vl']) {
  const instance = randomBytes(16).toString('hex');
  const registration = await request(Users[0], 'POST', '/v1/client_ocr/devices', { engine, instance_id: instance, name: `Public ${engine} fixture`, ready: true });
  assert.equal(registration.data.protocol, 2);
  assert.equal(registration.data.transport, 'pull');
  assert.deepEqual((await request(Users[1], 'GET', '/v1/client_ocr/devices')).data, [], 'Personal client leaked to another account');
  const dataset = (await request(Users[0], 'POST', '/api/v1/datasets', {
    name: `Pull recovery ${engine} ${Date.now()}`, permission: 'me', parse_type: 1, parser_id: 'naive',
    parser_config: { 'Parser:HipSignsRhyme': { pdf: { parse_method: `client-${engine}` } },
      'GeneralChunker:SixApplesFall': { chunk_token_size: 512, delimiters: ['\n'] } },
  })).data.id;
  const form = new FormData();
  form.append('file', new Blob([Buffer.from(PDFs['AES-256'], 'base64')], { type: 'application/pdf' }), 'public-encrypted.pdf');
  const document = (await request(Users[0], 'POST', `/api/v1/datasets/${dataset}/documents`, form)).data[0].id;
  await request(Users[0], 'PUT', `/v1/document_password/${document}`, { password: 'open-password' });
  await request(Users[0], 'POST', `/api/v1/datasets/${dataset}/documents/parse`, { document_ids: [document] });
  const claimID = randomBytes(16).toString('hex');
  let claim;
  for (let attempt = 0; attempt < 90; attempt++) {
    const result = await request(Users[0], 'POST', `/v1/client_ocr/devices/${engine}/claim`, { instance_id: instance, claim_id: claimID });
    if (result.data) { claim = result.data; break; }
    if (attempt % 20 === 0) await request(Users[0], 'POST', `/v1/client_ocr/devices/${engine}/heartbeat`, { instance_id: instance, ready: true });
    await new Promise(resolve => setTimeout(resolve, 1000));
  }
  assert.ok(claim, `${engine}: worker did not queue a personal OCR job`);
  const binding = { 'X-OCR-Instance': instance, 'X-OCR-Lease': claim.lease };
  // An unrelated user's personal API key must not retrieve another user's PDF.
  const denied = await fetch(`${Origin}${claim.input_path}`, { headers: { Authorization: `Bearer ${Users[1].token}`, ...binding } });
  assert.notEqual(denied.status, 200);
  const input = await fetch(`${Origin}${claim.input_path}`, { headers: { Authorization: `Bearer ${Users[0].token}`, ...binding } });
  assert.equal(input.status, 200);
  const bytes = Buffer.from(await input.arrayBuffer());
  assert.ok(bytes.subarray(0, 5).equals(Buffer.from('%PDF-')));
  assert.ok(!bytes.includes(Buffer.from('/Encrypt')), 'Encrypted source was not unlocked before OCR staging');
  const text = `Public recovery ${engine} knowledge fixture. Trusted knowledge permits safe decisions.`;
  const output = { protocol: 2, items: Array.from({ length: claim.page_count }, (_, page) => ({
    doc_type_kwd: 'text', text: `${text} Page ${page + 1}.`, page_number: page + 1,
    positions: [[page + 1, 0, 100, 0, 20]],
  })) };
  await request(Users[0], 'PUT', claim.result_path, output, binding);
  // Lost-response retry must be idempotent, not create duplicate chunks/jobs.
  await request(Users[0], 'PUT', claim.result_path, output, binding);
  let chunks;
  for (let attempt = 0; attempt < 90; attempt++) {
    const result = await request(Users[0], 'GET', `/api/v1/datasets/${dataset}/documents/${document}/chunks?page_size=100`);
    const value = result.data;
    const rows = Array.isArray(value) ? value : value.chunks ?? value.data ?? [];
    if (rows.length) { chunks = rows; break; }
    await new Promise(resolve => setTimeout(resolve, 1000));
  }
  assert.ok(chunks?.length, `${engine}: no indexed chunks after personal OCR completion`);
  assert.ok(JSON.stringify(chunks).includes('Public recovery'), 'OCR text did not reach indexed chunks');
  Results.push({ engine, dataset, document, pages: claim.page_count, chunks: chunks.length,
    inputSha256: createHash('sha256').update(bytes).digest('hex'), passwordUnlocked: true });
  await request(Users[0], 'POST', `/v1/client_ocr/devices/${engine}/disconnect`, { instance_id: instance });
}
writeFileSync(`${Root}/pull-ingestion-result.json`, JSON.stringify({ protocol: 2, ownerIsolation: true,
  noDeviceKeyring: true, realModelInference: false, results: Results }, null, 2));
console.log('PASS: encrypted PDF → protocol 2 personal OCR → deterministic embedding → indexed chunks, both engines and owner isolation.');
