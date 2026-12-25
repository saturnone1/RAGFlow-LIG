// Isolated fixture API → durable worker → real Infinity. No model weights or company APIs.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';

const Root = process.env.LIG_TEST_STATE;
if (!Root || !process.env.LIG_TEST_PROJECT?.startsWith('lig-v1-recovery-')) throw new Error('Select isolated recovery stack');
const Users = JSON.parse(readFileSync(`${Root}/test-users.json`));
const Fixture = JSON.parse(readFileSync(`${Root}/pull-ingestion-result.json`)).results[0];
const Dataset = Fixture.dataset;
const Origin = 'http://127.0.0.1:42481';
async function request(user, method, path, body, success = true) {
  const response = await fetch(`${Origin}${path}`, { method, headers: {
    Authorization: `Bearer ${user.token}`, 'Content-Type': 'application/json',
  }, body: body === undefined ? undefined : JSON.stringify(body) });
  const result = await response.json();
  if (success) assert.equal(result.code, 0, `${method} ${path}: ${result.message}`);
  return result;
}
const Owner = Users[0];
const Path = `/api/v1/datasets/${Dataset}`;
assert.match(Fixture.document, /^[a-f0-9]{32}$/);
const FileIDs = execFileSync('docker', ['exec', `${process.env.LIG_TEST_PROJECT}-mysql-1`, 'mysql',
  '-uroot', '-pisolated-v1-test-only', '-N', '-B', 'rag_flow', '-e',
  `SELECT file_id FROM file2document WHERE document_id='${Fixture.document}'`], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] })
  .trim().split(/\s+/).filter(Boolean);
assert.ok(FileIDs.length, 'Fixture has no original file mapping');
async function originalHash() {
  const response = await fetch(`${Origin}${Path}/documents/${Fixture.document}`, { headers: { Authorization: `Bearer ${Owner.token}` } });
  assert.equal(response.status, 200);
  return createHash('sha256').update(Buffer.from(await response.arrayBuffer())).digest('hex');
}
const OriginalHash = await originalHash();
const Models = ['rebuild-slow-rebuild-12', 'rebuild-same-8', 'rebuild-other-8'];
await request(Owner, 'PUT', '/api/v1/providers', { provider_name: 'OpenAI-API-Compatible' }, false);
const Instance = `shadow${Date.now()}`;
await request(Owner, 'POST', '/api/v1/providers/OpenAI-API-Compatible/instances', {
  instance_name: Instance, api_key: 'public-fixture-only', base_url: 'http://mock-embedding:8080/v1',
  model_info: Models.map(model_name => ({ model_name, model_type: ['embedding'], max_tokens: 2048 })),
});
const Evidence = [];
for (const name of Models) {
  const before = (await request(Owner, 'GET', Path)).data;
  const saved = (await request(Owner, 'PUT', Path, { embedding_model: `${name}@${Instance}@OpenAI-API-Compatible` })).data;
  assert.equal(saved.embedding_model, before.embedding_model, 'Saving target changed serving model before build');
  assert.ok(saved.embedding_migration?.id, 'No durable migration returned');
  const id = saved.embedding_migration.id;
  assert.notEqual((await request(Users[1], 'GET', `${Path}/embedding-migration`, undefined, false)).code, 0, 'Private migration leaked');
  assert.notEqual((await request(Users[1], 'POST', `${Path}/embedding-migration/${id}/cancel`, {}, false)).code, 0, 'Other account cancelled migration');
  if (name === Models[0]) {
    const instancePath = `/api/v1/providers/OpenAI-API-Compatible/instances/${Instance}`;
    const mutations = [
      ['PUT', instancePath, { base_url: 'http://mock-embedding:8080/changed' }],
      ['PATCH', `${instancePath}/models/${name}`, { status: 'inactive' }],
      ['DELETE', `${instancePath}/models`, { model_name: [name] }],
      ['POST', `${Path}/documents/${Fixture.document}/chunks`, { content: 'This write must wait.' }],
      ['DELETE', `${Path}/documents`, { document_ids: [Fixture.document] }],
      ['DELETE', '/api/v1/datasets', { ids: [Dataset] }],
      ['DELETE', '/api/v1/files', { ids: FileIDs }],
      ['POST', '/api/v1/files/move', { src_file_ids: FileIDs.slice(0, 1), new_name: 'must-not-rename.pdf' }],
    ];
    for (const [method, path, body] of mutations) {
      assert.equal((await request(Owner, method, path, body, false)).code, 409, `Migration did not fence ${method} ${path}`);
    }
    assert.equal((await request(Owner, 'GET', `${Path}/embedding-migration`)).data.id, id);
    assert.equal(await originalHash(), OriginalHash, 'Rejected deletion changed original file bytes');
  }
  let final;
  let searchesWhileBuilding = 0;
  for (let attempt = 0; attempt < 120; attempt++) {
    const status = (await request(Owner, 'GET', `${Path}/embedding-migration`)).data;
    assert.equal(status.id, id);
    const search = await request(Owner, 'POST', `${Path}/search`, { question: 'Public recovery knowledge', similarity_threshold: 0, page_size: 10 });
    assert.ok(search.data.total > 0, 'Serving search disappeared during migration');
    if (status.phase === 'waiting' || status.phase === 'building') searchesWhileBuilding++;
    else { final = status; break; }
    await new Promise(resolve => setTimeout(resolve, 500));
  }
  assert.equal(final?.phase, 'completed', `Shadow migration failed: ${JSON.stringify(final)}`);
  assert.equal(final.processed_chunks, final.total_chunks);
  assert.equal(final.vector_dimension, name.includes('12') ? 12 : 8);
  const after = (await request(Owner, 'GET', Path)).data;
  assert.equal(after.embedding_model, final.target_embedding_id, 'Serving model did not switch with index');
  // A serving embedding cannot be removed, while an endpoint-only save must
  // preserve the omitted model list and continue serving the same model.
  const instancePath = `/api/v1/providers/OpenAI-API-Compatible/instances/${Instance}`;
  assert.equal((await request(Owner, 'DELETE', `${instancePath}/models`, { model_name: [name] }, false)).code, 409);
  await request(Owner, 'PUT', instancePath, { base_url: 'http://mock-embedding:8080/v1' });
  assert.equal((await request(Owner, 'GET', Path)).data.embedding_model, final.target_embedding_id);
  assert.ok((await request(Owner, 'POST', `${Path}/search`, { question: 'Public recovery knowledge', similarity_threshold: 0, page_size: 10 })).data.total > 0);
  Evidence.push({ name, id, searchesWhileBuilding, chunks: final.total_chunks, dimension: final.vector_dimension });
}
// Revoke a live candidate, not the serving index. The slow fixture leaves
// time to observe the builder lease without running an actual model.
const serving = (await request(Owner, 'GET', Path)).data.embedding_model;
const cancelTarget = `${Models[0]}@${Instance}@OpenAI-API-Compatible`;
const pending = (await request(Owner, 'PUT', Path, { embedding_model: cancelTarget })).data.embedding_migration;
for (let attempt = 0; attempt < 30; attempt++) {
  const status = (await request(Owner, 'GET', `${Path}/embedding-migration`)).data;
  if (status.phase === 'building') break;
  assert.equal(status.phase, 'waiting');
  await new Promise(resolve => setTimeout(resolve, 100));
}
await request(Owner, 'POST', `${Path}/embedding-migration/${pending.id}/cancel`, {});
await request(Owner, 'POST', `${Path}/embedding-migration/${pending.id}/cancel`, {});
assert.equal((await request(Owner, 'GET', `${Path}/embedding-migration`)).data.phase, 'cancelled');
assert.equal((await request(Owner, 'GET', Path)).data.embedding_model, serving, 'Cancel changed serving model');
assert.ok((await request(Owner, 'POST', `${Path}/search`, { question: 'Public recovery knowledge', similarity_threshold: 0, page_size: 10 })).data.total > 0);
writeFileSync(`${Root}/shadow-reembedding-result.json`, JSON.stringify({ fixture: true, actualInfinity: true, modelInference: false, results: Evidence }, null, 2));
console.log(`PASS: old search retained, durable worker builds, model/index switches, private account isolation. ${JSON.stringify(Evidence)}`);
