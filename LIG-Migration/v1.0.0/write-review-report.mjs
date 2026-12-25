import assert from 'node:assert/strict';
import {readFileSync,writeFileSync} from 'node:fs';
import {execFileSync} from 'node:child_process';
const Root='F:/LIG-RAGFlow-Migration/v1.0.0';
const read=name=>JSON.parse(readFileSync(`${Root}/${name}.json`));
const ui=read('ui-review-tests-20261115');assert.equal(ui.success,true);assert.equal(ui.numFailedTests,0);
const events=readFileSync(`${Root}/go-review-tests-20261115.log`,'utf8').split(/\r?\n/).filter(line=>line.startsWith('{')).map(line=>JSON.parse(line));
assert.ok(events.length>0);assert.ok(!events.some(event=>event.Action==='fail'));
const packages=['ragflow/internal/clientocr','ragflow/internal/ingestion/component'];
for(const pkg of packages)assert.ok(events.some(event=>event.Package===pkg&&event.Action==='pass'&&!event.Test),pkg);
const errors=name=>readFileSync(`${Root}/${name}`,'utf8').split(/\r?\n/).filter(line=>line.includes('error TS')).map(line=>line.replace(/\(\d+,\d+\)/,'(line)')).sort();
const baseline=errors('type-check-baseline.log'),current=errors('type-check-review-20261115.log');assert.deepEqual(current,baseline);
const recovery=read('ocr-truncated-recovery-result-20261115');assert.equal(recovery.truncated_response_recovered,true);assert.ok(recovery.delayed_redelivery_ms>=290000);
const enrollment=read('device-reregistration-review-20261115');assert.equal(enrollment.active_device_generation_preserved,true);assert.equal(enrollment.cross_account_takeover_blocked,true);
const image='lig/ragflow-ui:v1.0.0-migration.20261115';
const imageId=execFileSync('docker',['image','inspect',image,'--format','{{.Id}}'],{encoding:'utf8'}).trim();
const runningId=execFileSync('docker',['inspect','lig-v1-migration-api-1','--format','{{.Image}}'],{encoding:'utf8'}).trim();assert.equal(imageId,runningId);
const report={reviewed_at:new Date().toISOString(),scope:'isolated-v1.0.0-not-promoted',previous_report:'validation-result.json',image,image_id:imageId,real_model_test_requests:false,
  fixed:['cancellation cleanup after an accepted PUT with a lost response','retry interrupted OCR JSON/HTTP reads instead of permanently failing documents','distinguish transient registry SQL failures from device revocation','preserve active generation on identical parallel device enrollment','reject malformed OCR text/position data instead of silently truncating page references','discard stale UI health responses and preserve request-account authentication'],
  checks:{go_packages:packages,go_pass_events:events.filter(event=>event.Action==='pass'&&event.Test).length,frontend:{passed:ui.numPassedTests,suites:ui.numPassedTestSuites,failed:ui.numFailedTests,production_build:true,changed_file_lint_errors:0},typescript:{baseline_errors:baseline.length,current_errors:current.length,new_errors:0,whole_project_passed:false},interrupted_response_recovery:recovery,identical_enrollment:enrollment,account_scope_and_mcp:read('api-test-result'),mcp_account_switch:read('mcp-account-switch-result'),mcp_crud:read('mcp-crud-result'),existing_data:read('existing-data-result')},
  environment:{wsl_service:'Running / Manual',docker:'running',url:'http://127.0.0.1:42481'},
  limits:['Production was not upgraded and no distribution bundle was rebuilt.','Real OCR quality/VRAM/company model endpoints were not exercised.','The official-source 63 TypeScript diagnostics remain.','Remote cleanup is best-effort when a personal PC is unreachable.']};
writeFileSync(new URL('./review-20261115.json',import.meta.url),JSON.stringify(report,null,2)+'\n');
console.log('Saved current review report after checking actual test artifacts and running image.');
