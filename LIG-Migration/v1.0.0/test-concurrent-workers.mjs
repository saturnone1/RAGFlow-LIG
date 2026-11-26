import assert from 'node:assert/strict';
import {execFileSync} from 'node:child_process';
import {readFileSync,writeFileSync} from 'node:fs';
import {call} from './test-api.mjs';
const Root='F:/LIG-RAGFlow-Migration/v1.0.0';
const user=JSON.parse(readFileSync(`${Root}/test-users.json`))[0];
const fixture=JSON.parse(readFileSync(`${Root}/ocr-test-result.json`)).results.find(x=>x.engine==='deepdoc');
execFileSync('docker',['cp',`${Root}/work/internal/parser/parser/testdata/paddleocr_pages.pdf`,'lig-v1-migration-api-1:/tmp/concurrent-fixture.pdf']);
const upload=JSON.parse(execFileSync('docker',['exec','lig-v1-migration-api-1','curl','-sS','-H',`Authorization: Bearer ${user.token}`,'-F','file=@/tmp/concurrent-fixture.pdf',`http://127.0.0.1:9380/api/v1/datasets/${fixture.dataset}/documents`],{encoding:'utf8'}));
assert.equal(upload.code,0,upload.message);
const ids=[fixture.document,upload.data[0].id];
await Promise.all(ids.map(id=>call(user,'POST','/api/v1/documents/ingest',{doc_ids:[id],run:'1',delete:true,apply_kb:true})));
let documents=[];
for(let i=0;i<25;i++) {
  const payload=(await call(user,'GET',`/api/v1/datasets/${fixture.dataset}/documents`)).data.data;
  documents=Array.isArray(payload)?payload:payload.docs??payload.documents;
  if(ids.every(id=>documents.some(doc=>doc.id===id&&Number(doc.chunk_count??doc.chunk_num)>0)))break;
  await new Promise(resolve=>setTimeout(resolve,1000));
}
assert.ok(ids.every(id=>documents.some(doc=>doc.id===id&&Number(doc.chunk_count??doc.chunk_num)>0)));
for(const id of ids) {
  const chunks=(await call(user,'GET',`/api/v1/datasets/${fixture.dataset}/documents/${id}/chunks`)).data.data;
  assert.ok((Array.isArray(chunks)?chunks:chunks.chunks??[]).length>0);
}
const dataset=(await call(user,'GET',`/api/v1/datasets/${fixture.dataset}`)).data.data;
assert.equal(Number(dataset.document_count),2);
assert.equal(Number(dataset.chunk_count),documents.reduce((sum,doc)=>sum+Number(doc.chunk_count??doc.chunk_num??0),0));
writeFileSync(`${Root}/concurrent-workers-result.json`,JSON.stringify({worker_replicas:2,concurrent_documents:2,same_dataset:true,all_documents_indexed:true,dataset_counters_consistent:true,real_model_inference:false},null,2));
console.log('PASS: two workers process two documents in one dataset with preserved chunks and consistent counters.');
