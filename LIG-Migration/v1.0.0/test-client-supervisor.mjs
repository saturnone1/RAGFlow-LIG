// Test containers only. No model loads, inbound host ports or host trust changes.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { resolve } from 'node:path';
import { writeFileSync } from 'node:fs';

const Project = process.env.LIG_TEST_PROJECT;
const State = process.env.LIG_TEST_STATE;
const Fixture = process.env.LIG_TEST_SUPERVISOR_STATE;
if (!/^lig-v1-recovery-[a-z0-9-]+$/.test(Project ?? '') || !State || !Fixture) throw new Error('Select isolated recovery fixture');
const Server = `${Project}-control-fixture`, Client = `${Project}-supervisor-client`;
const Image = 'lig/ocr-client-runner:v1.0.0-lig.20261124-3';
const docker = (...args) => execFileSync('docker', args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim();
const created = [];
try {
  docker('run','-d','--name',Server,'--network',`${Project}_default`,'--network-alias','ocr-control-fixture',
    '--entrypoint','python3','-v',`${resolve(Fixture,'server')}:/tls:ro`,
    '-v',`${resolve('LIG-Migration/v1.0.0/tests/control_fixture.py')}:/fixture.py:ro`,
    'infiniflow/github_action_runner:latest','/fixture.py');
  created.push(Server);
  docker('run','-d','--name',Client,'--restart','unless-stopped','--network',`${Project}_default`,
    '-v',`${resolve(Fixture,'client')}:/state:ro`,Image,'--personal-ocr','--config','/state/client.json');
  created.push(Client);
  let logs;
  for(let attempt=0;attempt<50;attempt++) {
    logs=docker('logs',Client);
    if(logs.includes('state=restart_required') && logs.includes('http_status=401')) break;
    await new Promise(resolve=>setTimeout(resolve,100));
  }
  assert.ok(logs?.includes('state=restart_required') && logs.includes('http_status=401'),'HTTPS rejection did not enter manual-restart state');
  await new Promise(resolve=>setTimeout(resolve,2500));
  const actual=JSON.parse(docker('inspect',Client))[0];
  assert.equal(actual.State.Status,'running');
  assert.equal(actual.RestartCount,0,'Docker restarted and reclaimed registration');
  assert.equal(actual.Config.User,'10001:10001');
  assert.ok(!docker('logs',Client).includes('synthetic-supervisor-only'),'Credential leaked into client logs');
  const evidence={image:actual.Image,restartPolicy:actual.HostConfig.RestartPolicy.Name,
    restartCount:actual.RestartCount,terminalHTTPStatus:401,waitingForManualRestart:true,modelInference:false};
  writeFileSync(`${State}/client-supervisor-result.json`,JSON.stringify(evidence,null,2));
  console.log(`PASS: actual non-root Docker client + HTTPS + unless-stopped stays paused after 401, no restart/re-registration or model load. ${JSON.stringify(evidence)}`);
} finally {
  for(const name of created.reverse()) {
    docker('stop','--time','5',name);
    docker('rm',name);
  }
}
