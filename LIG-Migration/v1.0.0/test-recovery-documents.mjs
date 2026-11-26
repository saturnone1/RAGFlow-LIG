// Public synthetic PDFs only. Never reads a user's desktop or production volumes.
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { call } from './test-api.mjs';

const Root = process.env.LIG_TEST_STATE;
if (!Root || !process.env.LIG_TEST_PROJECT?.startsWith('lig-v1-recovery-')) throw new Error('Select the isolated recovery stack and fixture state');
const Users = JSON.parse(readFileSync(`${Root}/test-users.json`));
const Fixtures = JSON.parse(readFileSync(new URL('./overlay/internal/deepdoc/parser/pdf/pdfium/testdata/passwords.json', import.meta.url)));
const Origin = 'http://127.0.0.1:42481';
const Hash = (bytes) => createHash('sha256').update(bytes).digest('hex');
const File = `${Root}/document-fixtures.json`;
const Reuse = process.argv.includes('--reuse');
let Documents;
if (Reuse) {
  Documents = JSON.parse(readFileSync(File));
} else {
  Documents = [];
  const samples = [['plain', 'readable'], ['AES-256', 'password_required'], ['unicode', 'password_required'], ['permissions', 'readable']];
  for (const [name, status] of samples) {
    const bytes = Buffer.from(Fixtures[name], 'base64');
    const form = new FormData();
    form.append('file', new Blob([bytes], { type: 'application/pdf' }), `${name}.pdf`);
    const response = await fetch(`${Origin}/api/v1/datasets/${Users[0].private}/documents`, {
      method: 'POST', headers: { Authorization: `Bearer ${Users[0].token}` }, body: form,
    });
    assert.equal(response.status, 200);
    const body = await response.json();
    assert.equal(body.code, 0, `Public PDF upload ${name}: ${body.message}`);
    assert.equal(body.data.length, 1);
    assert.equal(body.data[0].pdf_status, status);
    Documents.push({ id: body.data[0].id, name, hash: Hash(bytes), encrypted: status === 'password_required' });
  }
  // Valid PDF with a large comment section and a final pointer to its unchanged xref.
  const plain = Buffer.from(Fixtures.plain, 'base64');
  const xref = plain.toString('latin1').match(/startxref\s+(\d+)\s+%%EOF/)[1];
  const large = Buffer.concat([plain, Buffer.from('\n% ' + 'public-upload-fixture '.repeat(100000) + `\nstartxref\n${xref}\n%%EOF\n`)]);
  assert.ok(large.length > 2 * 1024 * 1024);
  const form = new FormData();
  form.append('file', new Blob([large], { type: 'application/pdf' }), 'large-public-fixture.pdf');
  const uploaded = await fetch(`${Origin}/api/v1/datasets/${Users[0].private}/documents`, {
    method: 'POST', headers: { Authorization: `Bearer ${Users[0].token}` }, body: form,
  });
  assert.equal(uploaded.status, 200, 'Web proxy rejected a PDF over 2 MiB');
  const body = await uploaded.json();
  assert.equal(body.code, 0);
  assert.equal(body.data[0].pdf_status, 'readable');
  Documents.push({ id: body.data[0].id, name: 'large', hash: Hash(large), encrypted: false });
  for (const document of Documents.filter((doc) => doc.encrypted)) {
    const before = await call(Users[0], 'GET', `/v1/document_password/${document.id}`);
    assert.equal(before.data.data.configured, false);
    await call(Users[0], 'PUT', `/v1/document_password/${document.id}`, { password: document.name === 'unicode' ? '한글 암호 🔐' : 'open-password' });
  }
  writeFileSync(File, JSON.stringify(Documents, null, 2));
}
for (const document of Documents) {
  const response = await fetch(`${Origin}/api/v1/datasets/${Users[0].private}/documents/${document.id}`, {
    headers: { Authorization: `Bearer ${Users[0].token}` },
  });
  assert.equal(response.status, 200);
  assert.equal(Hash(Buffer.from(await response.arrayBuffer())), document.hash, 'Original PDF was rewritten');
  const status = await call(Users[0], 'GET', `/v1/document_password/${document.id}`);
  assert.equal(status.data.data.configured, document.encrypted);
  assert.equal((await call(Users[1], 'GET', `/v1/document_password/${document.id}`, undefined, false)).data.code, 403);
  assert.equal((await call(Users[1], 'PUT', `/v1/document_password/${document.id}`, { clear: true }, false)).data.code, 403);
}
writeFileSync(`${Root}/document-recovery-result.json`, JSON.stringify({ documents: Documents.length, uploadAbove2MiB: true,
  originalBytesPreserved: true, passwordStatusOwnerScope: true, serverKeyConfiguredManually: false,
  checkedAfterRestart: Reuse, realModelInference: false }, null, 2));
console.log(`PASS: ${Documents.length} public PDFs, >2 MiB upload, unchanged originals, standard/Korean passwords, cross-account access denied${Reuse ? ', after restart' : ''}.`);
