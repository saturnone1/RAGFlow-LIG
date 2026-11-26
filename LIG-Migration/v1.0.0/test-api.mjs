// 실제 Go API와 두 MCP 서버를 호출하는 격리 통합 검사입니다. 모델을 실행하지 않습니다.
import assert from 'node:assert/strict';
import { constants, publicEncrypt } from 'node:crypto';
import { execFile } from 'node:child_process';
import { readFileSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { resolve } from 'node:path';

const Prefix = process.env.LIG_TEST_PROJECT ?? 'lig-v1-migration';
if (!/^lig-v1-[a-z0-9-]+$/.test(Prefix)) throw new Error('Only the isolated v1 project is allowed');
const Directory = process.env.LIG_TEST_STATE ?? 'F:/LIG-RAGFlow-Migration/v1.0.0';
const PublicKey = '-----BEGIN PUBLIC KEY-----\nMIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEArq9XTUSeYr2+N1h3Afl/z8Dse/2yD0ZGrKwx+EEEcdsBLca9Ynmx3nIB5obmLlSfmskLpBo0UACBmB5rEjBp2Q2f3AG3Hjd4B+gNCG6BDaawuDlgANIhGnaTLrIqWrrcm4EMzJOnAOI1fgzJRsOOUEfaS318Eq9OVO3apEyCCt0lOQK6PuksduOjVxtltDav+guVAA068NrPYmRNabVKRNLJpL8w4D44sfth5RvZ3q9t+6RTArpEtc5sh5ChzvqPOzKGMXW83C95TxmXqpbK6olN4RevSfVjEAgCydH6HN6OhtOQEcnrU97r9H0iZOWwbw3pVrZiUkuRD1R56Wzs2wIDAQAB\n-----END PUBLIC KEY-----';
const Password = () => publicEncrypt({ key: PublicKey, padding: constants.RSA_PKCS1_PADDING }, Buffer.from(Buffer.from('isolated-v1-only-20261111').toString('base64'))).toString('base64');

export async function call(user, method, path, body, expected = true, target = 'api') {
  const args = ['exec', '-i', `${Prefix}-api-1`, 'curl', '-sS', '--max-time', '45', '-X', method, '-D', '-', '-H', 'Content-Type: application/json'];
  if (user) args.push('-H', `Authorization: Bearer ${user.token}`);
  if (user?.session) args.push('-H', `Mcp-Session-Id: ${user.session}`);
  args.push('-H', 'Accept: application/json, text/event-stream');
  if (body !== undefined) args.push('--data-binary', '@-');
  args.push(target === 'mcp' ? 'http://mcp:8080/mcp' : `http://127.0.0.1:9380${path}`);
  const output = await new Promise((resolve, reject) => {
    const child = execFile('docker', args, { encoding: 'utf8', maxBuffer: 8<<20 }, (error, stdout) => {
      if (error) { reject(new Error(`Request transport failed: ${method} ${path}`)); return; }
      resolve(stdout);
    });
    child.stdin.end(body === undefined ? '' : JSON.stringify(body));
  });
  const split = output.indexOf('\r\n\r\n');
  const header = output.slice(0, split);
  let text = output.slice(split+4);
  if (text.startsWith('event:') || text.startsWith('data:')) text = text.split('\n').filter((line) => line.startsWith('data: ')).at(-1)?.slice(6);
  const data = JSON.parse(text);
  if (expected && target === 'api') assert.equal(data.code, 0, `${method} ${path}: ${data.message}`);
  return { data, headers: Object.fromEntries(header.split('\r\n').slice(1).map((line) => { const i=line.indexOf(':'); return [line.slice(0,i).toLowerCase(),line.slice(i+1).trim()]; })) };
}

async function account(index) {
  const email = `v1-migration-${index}@example.com`;
  await call(null, 'POST', '/api/v1/users', { email, nickname: `V1 test ${index}`, password: Password() }, false);
  const login = await call(null, 'POST', '/api/v1/auth/login', { email, password: Password() });
  const user = { id: login.data.data.id, email, token: login.headers.authorization };
  const key = await call(user, 'POST', '/api/v1/system/tokens');
  user.token = key.data.data.token;
  await call(user, 'PUT', '/api/v1/providers', { provider_name: 'HuggingFace' });
  await call(user, 'POST', '/api/v1/providers/HuggingFace/instances', { instance_name: 'mock', api_key: 'test-only', base_url: 'http://mock-embedding:8080', model_info: [{ model_name: 'hash-fixture', model_type: ['embedding'], max_tokens: 2048 }] }, false);
  await call(user, 'PATCH', '/api/v1/models/default', { model_type: 'embedding', model_provider: 'HuggingFace', model_instance: 'mock', model_name: 'hash-fixture' });
  const suffix = Date.now();
  user.private = (await call(user, 'POST', '/api/v1/datasets', { name: `Private v1 ${index} ${suffix}`, permission: 'me', parse_type: 1, parser_id: 'naive' })).data.data.id;
  user.shared = (await call(user, 'POST', '/api/v1/datasets', { name: `Team v1 ${index} ${suffix}`, permission: 'team', parse_type: 1, parser_id: 'naive' })).data.data.id;
  return user;
}

async function run() {
const Reuse = process.argv.includes('--reuse');
const Users = Reuse ? JSON.parse(readFileSync(`${Directory}/test-users.json`)) : await Promise.all([0,1,2].map(account));
writeFileSync(`${Directory}/test-users.json`, JSON.stringify(Users));
for (let i=0; !Reuse && i<Users.length; i++) {
  await call(Users[i], 'POST', `/api/v1/tenants/${Users[i].id}/users`, { email: Users[(i+1)%Users.length].email });
}

await Promise.all(Array.from({ length: 12 }, async (_, index) => {
  const user = Users[index%3], owner = Users[(index%3+2)%3];
  const visible = (await call(user, 'GET', '/api/v1/datasets?page_size=100')).data.data;
  const fixtures = new Set(Users.flatMap(x => [x.private, x.shared]));
  assert.deepEqual(new Set(visible.map((item) => item.id).filter(id => fixtures.has(id))), new Set([user.private, user.shared, owner.shared]));
  assert.ok(visible.every(item => item.tenant_id === user.id || item.permission === 'team'));
  assert.notEqual((await call(user, 'GET', `/api/v1/datasets/${owner.private}`, undefined, false)).data.code, 0);
  assert.notEqual((await call(user, 'GET', `/api/v1/datasets/${owner.private}/documents`, undefined, false)).data.code, 0);
  assert.notEqual((await call(user, 'PUT', `/api/v1/datasets/${owner.shared}`, { permission: 'me' }, false)).data.code, 0);
  const modelPayload = (await call(user, 'GET', '/api/v1/models')).data.data;
  const models = Array.isArray(modelPayload) ? modelPayload : modelPayload.models;
  assert.ok(Array.isArray(models));
  assert.ok(models.every((model) => model.tenant_id === user.id));
}));

for (const user of Users) {
  const initialized = await call(user, 'POST', '/api/v1/mcp', { jsonrpc: '2.0', id: 1, method: 'initialize', params: { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'isolated-v1', version: '1' } } }, false);
  assert.ok(initialized.data.result);
  const tools = await call(user, 'POST', '/api/v1/mcp', { jsonrpc: '2.0', id: 2, method: 'tools/list' }, false);
  assert.ok(tools.data.result.tools.length > 0);
}
await Promise.all(Users.map(async (user, index) => {
  const initialized = await call(user, 'POST', '', { jsonrpc: '2.0', id: 1, method: 'initialize', params: { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'isolated-lig-v1', version: '1' } } }, false, 'mcp');
  assert.ok(initialized.data.result);
  const identity = { ...user, session: initialized.headers['mcp-session-id'] };
  const result = await call(identity, 'POST', '', { jsonrpc: '2.0', id: 2, method: 'tools/call', params: { name: 'list_rag_flow_dataset_summaries', arguments: { pageSize: 100 } } }, false, 'mcp');
  assert.ok(!result.data.result.isError, 'Custom MCP summary tool failed');
  const payload = JSON.parse(result.data.result.content.find((part) => part.type === 'text').text);
  const expected = [user.private, user.shared, Users[(index+2)%3].shared];
  const fixtures = new Set(Users.flatMap(x => [x.private, x.shared]));
  assert.deepEqual(new Set(payload.data.map((item) => item.id).filter(id => fixtures.has(id))), new Set(expected));
  assert.ok(payload.data.every(item => item.tenant_id === user.id || item.permission === 'team'));
}));
writeFileSync(`${Directory}/api-test-result.json`, JSON.stringify({ version: 'v1.0.0', accounts: Users.length, parallel_requests: 12, private_dataset_isolation: true, team_read_only: true, model_owner_scope: true, official_mcp_handshake: true, custom_mcp_private_team_scope: true, real_model_inference: false }, null, 2));
console.log('PASS: 3 accounts, 12 concurrent callers, private/team/model scope, official MCP handshake; no real models.');
}
if (process.argv[1] && fileURLToPath(import.meta.url) === resolve(process.argv[1])) await run();
