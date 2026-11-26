import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { call } from './test-api.mjs';

const Root = process.env.LIG_TEST_STATE;
if (!Root || !process.env.LIG_TEST_PROJECT?.startsWith('lig-v1-recovery-')) throw new Error('Select isolated recovery stack');
const Users = JSON.parse(readFileSync(`${Root}/test-users.json`));
const Dataset = JSON.parse(readFileSync(`${Root}/pull-ingestion-result.json`)).results[0].dataset;
let sequence = 1;
async function connect(user) {
  const result = await call(user, 'POST', '', { jsonrpc:'2.0',id:sequence++,method:'initialize',params:{protocolVersion:'2025-06-18',capabilities:{},clientInfo:{name:'shadow-index-fixture',version:'1'}}}, false, 'mcp');
  assert.ok(result.data.result);
  return { ...user, session:result.headers['mcp-session-id'] };
}
async function tool(user,name,args) {
  const result = await call(user,'POST','',{jsonrpc:'2.0',id:sequence++,method:'tools/call',params:{name,arguments:args}},false,'mcp');
  return result.data.result;
}
function payload(result) {
  assert.ok(!result.isError,'MCP tool rejected owner request');
  return JSON.parse(result.content.find(part=>part.type==='text').text);
}
const Owner=await connect(Users[0]), Other=await connect(Users[1]);
const ownerWorkspace=payload(await tool(Owner,'rag_flow_file_workspace',{}));
const otherWorkspace=payload(await tool(Other,'rag_flow_file_workspace',{}));
assert.equal(typeof ownerWorkspace.path,'string');
assert.equal(typeof otherWorkspace.path,'string');
assert.notEqual(ownerWorkspace.path,otherWorkspace.path,'MCP file workspace is not isolated by account');
for (const workspace of [ownerWorkspace, otherWorkspace]) assert.match(workspace.path,/^\/app\/mcp-files\/[a-f0-9]{64}$/);
const ownerFile=`${ownerWorkspace.path}/review-own-fixture.txt`, otherFile=`${otherWorkspace.path}/review-other-fixture.txt`;
const mcpContainer=`${process.env.LIG_TEST_PROJECT}-mcp-1`;
try {
  for (const file of [ownerFile,otherFile]) execFileSync('docker',['cp','RAGFlow-MCP-LIG/tests/fixture-ko.txt',`${mcpContainer}:${file}`],{stdio:'pipe'});
  const uploaded=payload(await tool(Owner,'upload_rag_flow_document',{datasetId:Dataset,filePath:ownerFile}));
  assert.equal(uploaded.code,0);
  const id=uploaded.data[0].id;
  assert.match(id,/^[a-f0-9]{32}$/);
  assert.ok((await tool(Owner,'upload_rag_flow_document',{datasetId:Dataset,filePath:otherFile})).isError,'MCP read another account workspace');
  const cleaned=await call(Owner,'DELETE',`/api/v1/datasets/${Dataset}/documents`,{ids:[id]});
  assert.equal(cleaned.data.code,0);
} finally {
  execFileSync('docker',['exec',mcpContainer,'rm','-f','--',ownerFile,otherFile],{stdio:'pipe'});
}
const status=payload(await tool(Owner,'get_rag_flow_embedding_migration',{datasetId:Dataset}));
assert.equal(status.code,0);
assert.equal(status.data.dataset_id,Dataset);
const denied=await tool(Other,'get_rag_flow_embedding_migration',{datasetId:Dataset});
if(!denied.isError)assert.notEqual(payload(denied).code,0,'MCP leaked private migration');
const cancelled=payload(await tool(Owner,'cancel_rag_flow_embedding_migration',{datasetId:Dataset,migrationId:status.data.id}));
assert.equal(cancelled.code,0);
const blocked=await tool(Other,'cancel_rag_flow_embedding_migration',{datasetId:Dataset,migrationId:status.data.id});
if(!blocked.isError)assert.notEqual(payload(blocked).code,0,'MCP cancelled another owner migration');
console.log('PASS: custom MCP account file workspaces, migration status/cancellation, personal credentials and cross-account denial; no real models.');
