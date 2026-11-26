// Isolated real HTTP/proxy/API tests; fixture sleeps, never runs a model.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const root = process.env.LIG_TEST_STATE;
if (!root || !process.env.LIG_TEST_PROJECT?.startsWith('lig-v1-recovery-')) {
  throw new Error('Select an isolated recovery stack');
}
const users = JSON.parse(readFileSync(`${root}/test-users.json`));
const headers = { Authorization: `Bearer ${users[0].token}`, 'Content-Type': 'application/json' };
const base = 'http://127.0.0.1:42481';
const dataset = 'b11a72433ea249db9b1d638bb26eb1c5';
const status = await fetch(`${base}/api/v1/datasets/${dataset}/embedding-migration`, { headers });
const migration = await status.json();
assert.equal(migration.code, 0);
assert.equal(migration.data, null, 'No migration must serialize as null, not {}');
console.log('PASS: no-job migration serializes as null over HTTP');

await Promise.all([false, true].map(async stream => {
  const started = performance.now();
  const response = await fetch(`${base}/api/v1/chat/to-model`, {
    method: 'POST', headers, signal: AbortSignal.timeout(240_000),
    body: JSON.stringify({ provider_name: 'OpenAI-API-Compatible',
      instance_name: 'BROWSER-REVIEW-NO-REAL-LLM', model_name: 'chat-fixture',
      question: 'public-fixture-delay190', stream }),
  });
  const body = await response.text();
  assert.equal(response.status, 200);
  assert.ok(body.includes('Fixture response; no language model was executed.'),
    `Late ${stream ? 'stream' : 'JSON'} response missing fixture answer`);
  const seconds = Math.round((performance.now() - started) / 1000);
  assert.ok(seconds >= 185, 'Fixture did not actually exceed the old server deadline');
  console.log(`PASS: ${stream ? 'SSE' : 'JSON'} delayed model response, ${seconds}s, no real inference`);
}));
