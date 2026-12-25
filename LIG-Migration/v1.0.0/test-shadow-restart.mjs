// Isolated HTTP/native-Infinity restart test. Hash vectors only; no OCR/LLM weights.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { readFileSync, writeFileSync } from 'node:fs';

const Project = process.env.LIG_TEST_PROJECT;
const Root = process.env.LIG_TEST_STATE;
if (!Root || !/^lig-v1-recovery-[a-z0-9-]+$/.test(Project ?? '')) throw new Error('Select isolated recovery stack');
const Users = JSON.parse(readFileSync(`${Root}/test-users.json`));
const Owner = Users[0];
const Fixture = JSON.parse(readFileSync(`${Root}/pull-ingestion-result.json`)).results[0];
const Origin = 'http://127.0.0.1:42481';
async function request(method, path, body) {
  const response = await fetch(`${Origin}${path}`, { method, headers: {
    Authorization: `Bearer ${Owner.token}`, ...(body instanceof FormData ? {} : { 'Content-Type': 'application/json' }),
  }, body: body === undefined ? undefined : body instanceof FormData ? body : JSON.stringify(body) });
  const result = await response.json();
  assert.equal(result.code, 0, `${method} ${path}: ${result.message}`);
  return result.data;
}
const SourceModel = (await request('GET', `/api/v1/datasets/${Fixture.dataset}`)).embedding_model;
const Dataset = (await request('POST', '/api/v1/datasets', {
  name: `Public shadow restart fixture ${Date.now()}`, permission: 'me', parse_type: 1, parser_id: 'naive', embedding_model: SourceModel,
})).id;
const Path = `/api/v1/datasets/${Dataset}`;
const upload = new FormData();
upload.append('file', new Blob(['Public restart fixture. No OCR model runs.'], { type: 'text/plain' }), 'public-restart.txt');
const Document = (await request('POST', `${Path}/documents`, upload))[0].id;
let next = 0;
await Promise.all(Array.from({ length: 4 }, async () => {
  while (next < 130) {
    const index = next++;
    await request('POST', `${Path}/documents/${Document}/chunks`, { content: `Public checkpoint recovery knowledge ${index}. Trusted restart decisions.` });
  }
}));
const Instance = `restart${Date.now()}`;
const Name = 'rebuild-slow-restart-rebuild-12';
await request('POST', '/api/v1/providers/OpenAI-API-Compatible/instances', {
  instance_name: Instance, api_key: 'public-fixture-only', base_url: 'http://mock-embedding:8080/v1',
  model_info: [{ model_name: Name, model_type: ['embedding'], max_tokens: 2048 }],
});
const Pending = (await request('PUT', Path, { embedding_model: `${Name}@${Instance}@OpenAI-API-Compatible` })).embedding_migration;
let checkpoint;
for (let attempt = 0; attempt < 180; attempt++) {
  const status = await request('GET', `${Path}/embedding-migration`);
  assert.equal(status.id, Pending.id);
  assert.ok(status.phase === 'waiting' || status.phase === 'building', `Migration ended before restart: ${status.phase}`);
  if (status.processed_chunks > 0 && status.processed_chunks < status.total_chunks) { checkpoint = status; break; }
  await new Promise(resolve => setTimeout(resolve, 200));
}
assert.ok(checkpoint, 'No durable partial checkpoint observed');
const Worker = `${Project}-worker-1`;
let stopped = false;
try {
  execFileSync('docker', ['stop', '--time', '10', Worker], { stdio: 'pipe' });
  stopped = true;
  const interrupted = await request('GET', `${Path}/embedding-migration`);
  assert.equal(interrupted.phase, 'building');
  assert.ok(interrupted.processed_chunks >= checkpoint.processed_chunks && interrupted.processed_chunks < interrupted.total_chunks);
  assert.equal((await request('GET', Path)).embedding_model, SourceModel);
  const restartAt = Date.now();
  execFileSync('docker', ['start', Worker], { stdio: 'pipe' });
  stopped = false;
  let final;
  let searches = 0;
  for (let attempt = 0; attempt < 160; attempt++) {
    const status = await request('GET', `${Path}/embedding-migration`);
    assert.equal(status.id, Pending.id);
    assert.ok(status.processed_chunks >= checkpoint.processed_chunks, 'Restart discarded the durable cursor');
    const result = await request('POST', `${Path}/search`, { question: 'Public recovery knowledge', similarity_threshold: 0, page_size: 10 });
    assert.ok(result.total > 0, 'Search failed while worker recovered');
    searches++;
    if (!['waiting', 'building'].includes(status.phase)) { final = status; break; }
    assert.equal((await request('GET', Path)).embedding_model, SourceModel);
    await new Promise(resolve => setTimeout(resolve, 700));
  }
  assert.equal(final?.phase, 'completed', `Restart did not resume: ${JSON.stringify(final)}`);
  assert.equal(final.total_chunks, 130);
  assert.equal(final.processed_chunks, 130);
  assert.equal(final.vector_dimension, 12);
  assert.equal((await request('GET', Path)).embedding_model, final.target_embedding_id);
  const evidence = { dataset: Dataset, document: Document, migration: Pending.id,
    checkpoint: checkpoint.processed_chunks, total: final.total_chunks, searchesWhileRecovering: searches,
    recoverySeconds: Math.round((Date.now() - restartAt) / 1000), realInfinity: true, realModelInference: false };
  writeFileSync(`${Root}/shadow-restart-result.json`, JSON.stringify(evidence, null, 2));
  console.log(`PASS: partial checkpoint → worker stop/start → lease takeover → verified atomic switch. ${JSON.stringify(evidence)}`);
} finally {
  if (stopped) execFileSync('docker', ['start', Worker], { stdio: 'pipe' });
}
