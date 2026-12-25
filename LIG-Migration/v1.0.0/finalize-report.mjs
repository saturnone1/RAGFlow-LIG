import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {execFileSync} from 'node:child_process';
import {createReadStream,readFileSync,writeFileSync} from 'node:fs';
const Root='F:/LIG-RAGFlow-Migration/v1.0.0';
const read=name=>JSON.parse(readFileSync(`${Root}/${name}.json`));
const digest=async path=>{const hash=createHash('sha256');for await(const chunk of createReadStream(path))hash.update(chunk);return hash.digest('hex');};
const normalize=path=>readFileSync(path,'utf8').split(/\r?\n/).filter(x=>/error TS/.test(x)).map(x=>x.replace(/\(\d+,\d+\)/,'(line)')).sort();
const baseline=normalize(`${Root}/type-check-baseline.log`),patched=normalize(`${Root}/type-check-patched.log`);
assert.deepEqual(patched,baseline,'No additional TypeScript diagnostics are allowed');
const report={
  reviewed_at:new Date().toISOString(),version:'v1.0.0',status:'isolated-migration-verified-not-promoted',
  original_runtime_and_source_untouched:true,real_model_inference:false,
  results:{api:read('api-test-result'),existing_data:read('existing-data-result'),personal_ocr:read('ocr-test-result'),offline_ocr:read('ocr-offline-result'),ocr_recovery:read('ocr-recovery-result'),mcp_crud:read('mcp-crud-result'),mcp_account_switch:read('mcp-account-switch-result'),settings_propagation:read('settings-propagation-result'),concurrent_workers:read('concurrent-workers-result')},
  checks:{frontend_jest:{suites:3,tests:30,passed:true},frontend_production_build:true,touched_frontend_lint_errors:0,typescript:{baseline_errors:baseline.length,patched_errors:patched.length,new_errors:0,whole_project_passed:false},focused_go_packages:['internal/clientocr','internal/ingestion/task','internal/ingestion/component','internal/permission','internal/service','internal/deepdoc/parser/pdf/pdfoxide'],native_page_batch_test:'87 pages -> 40/40/7',source_patches:JSON.parse(readFileSync(new URL('./targets.json',import.meta.url))).length,cold_restart_health_and_existing_data:true,worker_replicas_tested:2,browser:['login','home','dataset files','settings save/reload','personal OCR health','Korean/English','light/dark','390px settings without page overflow','1280px home','1440px settings']},
  copied_data:{initial_users:3,initial_datasets:4,initial_documents:5,initial_memberships:3,minio:{objects:704,bytes:393414318,sha256_verified:true},infinity:{tables:38,rows:171,row_hashes_verified:true,indexes_rebuilt_without_embedding:true}},
  snapshots:{},images:{},
  remaining_release_gates:['No production promotion or bundle update was performed.','Take coordinated DB/object/index backups with writes paused before cutover.','Real OCR quality, GPU memory, large-PDF throughput and company model/TLS endpoints need deployment-site validation.','Completed OCR windows can be reprocessed if a later pipeline stage fails; there is no permanent window-result cache.','Whole-project TypeScript has the same 63 upstream diagnostics; this is not reported as a clean type-check.','Personal OCR protocol accepts PDF; native server image OCR is blocked in company mode.','Staging Compose contains test credentials and must not be shipped as production deployment.'],
};
for(const name of ['upstream.tar.gz','snapshots/source-20261111.sql','snapshots/minio-current.tar','snapshots/infinity-rows.json'])report.snapshots[name]=await digest(`${Root}/${name}`);
for(const name of ['lig/ragflow-ui:v1.0.0-migration.20261111','lig/ragflow-mcp:v1.0.0-migration.20261111'])report.images[name]=JSON.parse(execFileSync('docker',['image','inspect',name,'--format','{{json .Id}}'],{encoding:'utf8'}));
writeFileSync(new URL('./validation-result.json',import.meta.url),JSON.stringify(report,null,2)+'\n');
console.log('Saved validation-result.json; no API keys, passwords or document contents included.');
