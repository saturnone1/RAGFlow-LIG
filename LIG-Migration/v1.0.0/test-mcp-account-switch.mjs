import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { call } from './test-api.mjs';
const Root=process.env.LIG_TEST_STATE ?? 'F:/LIG-RAGFlow-Migration/v1.0.0';
const users=JSON.parse(readFileSync(`${Root}/test-users.json`));
const initialized=await call(users[0],'POST','',{jsonrpc:'2.0',id:1,method:'initialize',params:{protocolVersion:'2025-06-18',capabilities:{},clientInfo:{name:'account-switch',version:'1'}}},false,'mcp');
const session=initialized.headers['mcp-session-id'];
const checks=await Promise.all([0,1,0,1].map(async(index,request)=>{
  const result=await call({...users[index],session},'POST','',{jsonrpc:'2.0',id:request+2,method:'tools/call',params:{name:'list_rag_flow_dataset_summaries',arguments:{pageSize:100}}},false,'mcp');
  if(result.data.error||result.data.result?.isError)return 'rejected';
  const content=JSON.parse(result.data.result.content.find(x=>x.type==='text').text);
  assert.ok(content.data.some(x=>x.id===users[index].private));
  assert.ok(!content.data.some(x=>x.id===users[1-index].private),'An MCP session must never retain another request\'s API key');
  return 'request-account-only';
}));
writeFileSync(`${Root}/mcp-account-switch-result.json`,JSON.stringify({shared_session_parallel_requests:4,outcomes:checks,cross_account_leak:false},null,2));
console.log('PASS: parallel account switches cannot leak another user\'s private datasets through a reused MCP session.');
