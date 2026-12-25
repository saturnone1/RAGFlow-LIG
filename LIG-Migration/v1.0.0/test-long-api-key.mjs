// Public synthetic credentials only. No company keys or real model calls.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';

const state = process.env.LIG_TEST_STATE;
const project = process.env.LIG_TEST_PROJECT;
if (!state || !/^lig-v1-recovery-[a-z0-9-]+$/.test(project ?? '')) throw new Error('Select isolated test stack');
const user = JSON.parse(readFileSync(`${state}/test-users.json`))[0];
const name = `public-long-key-${Date.now()}`;
const key = 'public-test-only.' + 'long-jwt-segment'.repeat(2048);
const headers = { Authorization: `Bearer ${user.token}`, 'Content-Type': 'application/json' };
const base = 'http://127.0.0.1:42481/api/v1/providers/OpenAI-API-Compatible/instances';
async function request(url, method, body) {
  const response = await fetch(url, { method, headers, body: body ? JSON.stringify(body) : undefined });
  const value = await response.json();
  assert.equal(value.code, 0, 'Synthetic provider request failed (credential omitted)');
  return value;
}
await request(base, 'POST', { instance_name: name, api_key: key, base_url: 'http://mock-embedding:8080/v1', model_info: [] });
const query = `SELECT SHA2(api_key,256) FROM tenant_model_instance WHERE instance_name='${name}'`;
const digest = () => execFileSync('docker', ['exec', `${project}-mysql-1`, 'mysql', '-uroot', '-pisolated-v1-test-only', '-D', 'rag_flow', '-N', '-e', query], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim();
const { createHash } = await import('node:crypto');
assert.equal(digest(), createHash('sha256').update(key).digest('hex'), 'Stored credential was truncated');
const longer = key + '.updated';
await request(`${base}/${encodeURIComponent(name)}`, 'PUT', { api_key: longer });
assert.equal(digest(), createHash('sha256').update(longer).digest('hex'), 'Updated credential was truncated');
const shown = await request(`${base}/${encodeURIComponent(name)}`, 'GET');
assert.ok(!JSON.stringify(shown).includes(longer), 'Saved API response exposed the credential');
console.log(`PASS: API creates/updates ${longer.length}-character credential; MySQL SHA-256 round-trip matches; masked read; no models executed.`);
