$ErrorActionPreference = "Stop"
$chartDirectory = $PSScriptRoot
if (-not (Get-Command helm -CommandType Application -ErrorAction SilentlyContinue)) {
    throw "helm을 찾을 수 없습니다."
}

& helm lint $chartDirectory
if ($LASTEXITCODE -ne 0) { throw "기본 Helm lint 실패" }

$basic = (& helm template lig $chartDirectory --namespace lig-ragflow) -join "`n"
if ($LASTEXITCODE -ne 0) { throw "기본 Helm 렌더링 실패" }

$all = (& helm template lig $chartDirectory --namespace lig-ragflow `
    --set paddleocr.enabled=true `
    --set embedding.enabled=true `
    --set paddleocrVl.enabled=true) -join "`n"
if ($LASTEXITCODE -ne 0) { throw "전체 옵션 Helm 렌더링 실패" }

foreach ($rendered in @($basic, $all)) {
    if ($rendered -match '/ragflow/\.venv|lig_runtime|--migrate-only|--enable-adminserver|--disable-taskexecutor') {
        throw "v1.1.0 Go 서버 기준이 아닌 Python 런타임 진입점이 렌더링 결과에 있습니다."
    }
    if ($rendered -notmatch 'args: \[--migrate\]') {
        throw "공식 --migrate 마이그레이션 initContainer가 없습니다."
    }
    if ($rendered -notmatch 'path: /api/v1/system/healthz') {
        throw "Go 서버 healthz 프로브가 없습니다."
    }
    if ($rendered -match '-worker\b') {
        throw "Go 단일 프로세스 서버 기준에서 별도 worker Deployment가 남아 있습니다."
    }
    foreach ($statefulName in @('lig-lig-ragflow-kvrocks', 'lig-lig-ragflow-nats')) {
        if ($rendered -notmatch "name: $statefulName") { throw "$statefulName StatefulSet/Service가 없습니다." }
    }
    if ($rendered -notmatch 'name: lig-lig-ragflow-internal') {
        throw "내부 API 전용 ClusterIP Service가 없습니다."
    }
}

$officialKvrocksPath = Join-Path $chartDirectory '..\RAGFlow\docker\kvrocks-entrypoint.sh'
if (Test-Path -LiteralPath $officialKvrocksPath) {
    $officialKvrocksScript = (Get-Content -Raw -LiteralPath $officialKvrocksPath) -replace "`r`n", "`n"
    $chartKvrocksScript = (Get-Content -Raw -LiteralPath (Join-Path $chartDirectory 'files\kvrocks-entrypoint.sh')) -replace "`r`n", "`n"
    if ($officialKvrocksScript -ne $chartKvrocksScript) { throw "files/kvrocks-entrypoint.sh가 공식 docker/kvrocks-entrypoint.sh와 다릅니다." }
}

$publicService = $basic.Split("---") | Where-Object {
    $_ -match '(?m)^kind: Service$' -and $_ -match '(?m)^  name: lig-lig-ragflow$'
} | Select-Object -First 1
if (-not $publicService -or $publicService -match 'port: 938[0-2]') {
    throw "웹 Service에 내부 API·관리·MCP 포트가 노출되어 있습니다."
}
if ($basic -notmatch 'http://lig-lig-ragflow-internal:9380') {
    throw "관리 MCP가 내부 API Service를 사용하지 않습니다."
}

if ($basic -notmatch 'RAGFLOW_MCP_LAUNCH_MODE: host' -or $basic -notmatch 'name: official-mcp') {
    throw "공식 MCP가 host 모드와 내부 Service 포트로 활성화되어 있지 않습니다."
}

if ($basic -match 'nvidia.com/gpu') { throw "기본 CPU 렌더링에 GPU 할당이 있습니다." }
if ($all -notmatch 'nvidia.com/gpu') { throw "PaddleOCR-VL VLM 렌더링에 GPU 할당이 없습니다." }
if ($all -notmatch 'name: paddleocr-vlm-server') { throw "PaddleOCR-VL 고정 VLM DNS Service가 없습니다." }
if ($all -notmatch 'replicas: 1\s+strategy:\s+type: Recreate') { throw "OCR 단일 replica/Recreate 정책이 없습니다." }

& helm template invalid $chartDirectory --set ragflow.api.replicas=2 *> $null
if ($LASTEXITCODE -eq 0) { throw "API replica 안전 검증이 작동하지 않습니다." }
& helm template invalid $chartDirectory --set kvrocks.enabled=false *> $null
if ($LASTEXITCODE -eq 0) { throw "필수 StatefulSet 검증이 작동하지 않습니다." }

Write-Host "LIG Kubernetes Helm 계약 검증 통과"
