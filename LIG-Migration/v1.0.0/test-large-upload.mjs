// 공개 PDF에 주석을 덧붙여 129 MiB로 만들고, 업로드/원본 다운로드만 검사합니다.
// OCR/청킹이나 모델 추론은 시작하지 않습니다.
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';

const Root = process.env.LIG_TEST_STATE;
if (!Root || !process.env.LIG_TEST_PROJECT?.startsWith('lig-v1-recovery-')) throw new Error('Select the isolated recovery stack');
const User = JSON.parse(readFileSync(`${Root}/test-users.json`))[0];
const Fixtures = JSON.parse(readFileSync(new URL('./overlay/internal/deepdoc/parser/pdf/pdfium/testdata/passwords.json', import.meta.url)));
const plain = Buffer.from(Fixtures.plain, 'base64');
const xref = plain.toString('latin1').match(/startxref\s+(\d+)\s+%%EOF/)[1];
const data = Buffer.concat([plain, Buffer.from('\n% public fixture '), Buffer.alloc(129 * 1024 * 1024, 0x20), Buffer.from(`\nstartxref\n${xref}\n%%EOF\n`)]);
const expectedHash = createHash('sha256').update(data).digest('hex');
const form = new FormData();
form.append('file', new Blob([data], { type: 'application/pdf' }), 'large-public-129m.pdf');
const origin = `http://127.0.0.1:42481/api/v1/datasets/${User.private}/documents`;
const started = performance.now();
const upload = await fetch(origin, { method: 'POST', headers: { Authorization: `Bearer ${User.token}` }, body: form });
assert.equal(upload.status, 200, 'Web/API rejected the large public fixture');
const result = await upload.json();
assert.equal(result.code, 0, result.message);
assert.equal(result.data[0].pdf_status, 'readable');
const uploadedMs = Math.round(performance.now() - started);
const document = result.data[0].id;
const download = await fetch(`${origin}/${document}`, { headers: { Authorization: `Bearer ${User.token}` } });
assert.equal(download.status, 200);
const hash = createHash('sha256');
let size = 0;
for await (const part of download.body) { hash.update(part); size += part.length; }
assert.equal(size, data.length);
assert.equal(hash.digest('hex'), expectedHash, 'Large PDF original bytes changed');
writeFileSync(`${Root}/large-upload-result.json`, JSON.stringify({ document, dataset: User.private, bytes: size,
  originalSha256: expectedHash, uploadMilliseconds: uploadedMs, parsed: false, realModelInference: false }, null, 2));
console.log(`PASS: ${size} bytes through Web/API, PDF inspection and unchanged original download; no parsing (${uploadedMs}ms upload).`);
