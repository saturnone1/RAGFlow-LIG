import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { call } from './test-api.mjs';
const Root='F:/LIG-RAGFlow-Migration/v1.0.0';
execFileSync('docker',['cp',`${Root}/work/internal/parser/parser/testdata/paddleocr_pages.pdf`,'lig-v1-migration-api-1:/tmp/personal-ocr-fixture.pdf']);
const user=JSON.parse(readFileSync(`${Root}/test-users.json`))[0];
const initialized=await call(user,'POST','',{jsonrpc:'2.0',id:1,method:'initialize',params:{protocolVersion:'2025-06-18',capabilities:{},clientInfo:{name:'migration-crud',version:'1'}}},false,'mcp');
const identity={...user,session:initialized.headers['mcp-session-id']};
let sequence=1;
const tested=[];
async function tool(name,args) {
  const result=await call(identity,'POST','',{jsonrpc:'2.0',id:++sequence,method:'tools/call',params:{name,arguments:args}},false,'mcp');
  assert.ok(!result.data.error,`${name}: protocol error`);
  assert.ok(!result.data.result.isError,`${name}: ${JSON.stringify(result.data.result.content)}`);
  const payload=JSON.parse(result.data.result.content.find(x=>x.type==='text').text);
  assert.ok(payload.code===undefined || payload.code===0,`${name}: ${payload.message}`);
  tested.push(name);return payload;
}
const dataset=(await tool('create_rag_flow_dataset',{name:`MCP v1 CRUD ${Date.now()}`,description:'Migration fixture',permission:'me'})).data.id;
await tool('update_rag_flow_dataset',{datasetId:dataset,description:'Updated through MCP v1'});
await tool('list_rag_flow_documents',{datasetId:dataset});
await tool('get_rag_flow_dataset_processing_status',{datasetId:dataset});
await tool('list_recent_failed_rag_flow_documents',{datasetId:dataset});
const upload=JSON.parse(execFileSync('docker',['exec','lig-v1-migration-api-1','curl','-sS','-H',`Authorization: Bearer ${user.token}`,'-F','file=@/tmp/personal-ocr-fixture.pdf',`http://127.0.0.1:9380/api/v1/datasets/${dataset}/documents`],{encoding:'utf8'}));
assert.equal(upload.code,0,upload.message);
const document=upload.data[0].id;
await tool('update_rag_flow_document',{datasetId:dataset,documentId:document,name:'mcp-fixture.pdf'});
await tool('get_rag_flow_document_stage_timing',{datasetId:dataset,documentId:document});
await tool('start_rag_flow_parsing',{datasetId:dataset,documentIds:[document]});
let chunks=[];
for(let i=0;i<20;i++) {
  const result=await tool('list_rag_flow_chunks',{datasetId:dataset,documentId:document});
  chunks=Array.isArray(result.data)?result.data:result.data?.chunks??[];
  if(chunks.length)break;
  await new Promise(resolve=>setTimeout(resolve,1000));
}
assert.ok(chunks.length>0,'MCP parsing must create chunks');
await tool('get_rag_flow_document_stage_timing',{datasetId:dataset,documentId:document});
await tool('delete_rag_flow_documents',{datasetId:dataset,documentIds:[document]});
await tool('delete_rag_flow_dataset',{datasetId:dataset});
writeFileSync(`${Root}/mcp-crud-result.json`,JSON.stringify({tools:[...new Set(tested)],real_model_inference:false},null,2));
console.log('PASS: MCP-LIG dataset/document CRUD, status, stage logs and personal OCR parsing; no real models.');
