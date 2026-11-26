import assert from 'node:assert/strict';
import { randomBytes } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { writeFileSync } from 'node:fs';
import { call } from './test-api.mjs';
const sql = query => execFileSync('docker', ['exec','-i','-e','MYSQL_PWD=isolated-v1-test-only','lig-v1-migration-mysql-1','mysql','-uroot','-N','rag_flow'],{input:query,encoding:'utf8'}).trim();
const rows = sql("SELECT k.id,k.tenant_id FROM knowledgebase k JOIN user u ON u.id=k.tenant_id WHERE u.email NOT LIKE 'v1-migration-%@example.com' AND k.status='1'").split('\n').filter(Boolean).map(line=>line.trim().split('\t'));
let datasetCount=0, documentCount=0, indexedDocuments=0;
for(const [dataset,owner] of rows) {
  assert.match(dataset,/^[a-f0-9]{32}$/); assert.match(owner,/^[a-f0-9]{32}$/);
  const token = `ragflow-${randomBytes(32).toString('hex')}`;
  sql(`INSERT INTO api_token (tenant_id,user_id,token,source) VALUES ('${owner}','${owner}','${token}','migration-test')`);
  try {
    const identity = {token};
    await call(identity,'GET',`/api/v1/datasets/${dataset}`);
    datasetCount++;
    const payload=(await call(identity,'GET',`/api/v1/datasets/${dataset}/documents`)).data.data;
    const documents=Array.isArray(payload)?payload:payload.docs??payload.documents;
    documentCount+=documents.length;
    for(const doc of documents) {
      if(Number(doc.chunk_count??doc.chunk_num)>0) {
        const result=(await call(identity,'GET',`/api/v1/datasets/${dataset}/documents/${doc.id}/chunks?page_size=100`)).data.data;
        assert.ok((Array.isArray(result)?result:result.chunks??[]).length>0,'Existing indexed document must expose its saved chunks');
        indexedDocuments++;
      }
    }
  } finally {
    sql(`DELETE FROM api_token WHERE token='${token}' AND source='migration-test'`);
  }
}
assert.ok(datasetCount>0);
writeFileSync('F:/LIG-RAGFlow-Migration/v1.0.0/existing-data-result.json',JSON.stringify({datasets:datasetCount,documents:documentCount,indexed_documents_read:indexedDocuments,real_model_inference:false},null,2));
console.log(`PASS: original dataset/documents readable in v1; ${indexedDocuments} existing indexed documents expose chunks without re-embedding.`);
