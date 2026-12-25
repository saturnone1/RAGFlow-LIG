// 테스트 전용 준비 상태 확인. Docker/WSL/방화벽 등 호스트 설정을 변경하지 않습니다.
if (!process.env.LIG_TEST_PROJECT?.startsWith('lig-v1-recovery-')) throw new Error('Select the isolated recovery stack');
let ready = false;
for (let attempt = 0; attempt < 90; attempt++) {
  try {
    const response = await fetch('http://127.0.0.1:42481/v1/client_ocr/policy', { signal: AbortSignal.timeout(2000) });
    const result = await response.json();
    if (response.ok && result.code === 0 && result.data.protocol === 2) { ready = true; break; }
  } catch { /* Dependency startup can briefly refuse a connection. */ }
  await new Promise(resolve => setTimeout(resolve, 1000));
}
if (!ready) throw new Error('The isolated API did not become ready');
console.log('PASS: isolated Web → API protocol 2 ready.');
