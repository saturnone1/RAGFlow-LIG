param([string]$ProjectName = "lig-ragflow")
$ErrorActionPreference = "Stop"

# 자원 상한이나 worker 수를 변경하지 않고 현재 사용량만 확인합니다.
$containerNames = @(docker ps --filter "label=com.docker.compose.project=$ProjectName" --format '{{.Names}}')
if ($LASTEXITCODE -ne 0) { throw "Docker 상태 조회에 실패했습니다." }
if ($containerNames.Count -eq 0) { throw "실행 중인 RAGFlow 컨테이너가 없습니다." }
Write-Host "현재 CPU·RAM 사용량 (Docker CPU 100%는 논리 코어 1개 사용량입니다)"
docker stats --no-stream --format '{{.Name}} | CPU {{.CPUPerc}} | RAM {{.MemUsage}}' @containerNames
if ($LASTEXITCODE -ne 0) { throw "컨테이너 사용량 조회에 실패했습니다." }

Write-Host "컨테이너 자원 상한: Memory/CPUQuota/NanoCpus가 0이면 미설정입니다."
docker inspect --format '{{.Name}} Memory={{.HostConfig.Memory}} CPUQuota={{.HostConfig.CpuQuota}} NanoCpus={{.HostConfig.NanoCpus}}' @containerNames
if ($LASTEXITCODE -ne 0) { throw "자원 설정 조회에 실패했습니다." }

# GPU가 연결된 RAG 컨테이너가 있을 때만 VRAM 사용량을 확인합니다.
foreach ($name in $containerNames) {
    if ($name -match 'worker-gpu|paddleocr-vl-vlm') {
        Write-Host "GPU 상태: $name (시스템 RAM과 GPU VRAM은 별개입니다)"
        docker exec $name nvidia-smi --query-gpu=name,memory.total,memory.used,utilization.gpu --format=csv,noheader
        if ($LASTEXITCODE -ne 0) { Write-Warning "$name 에서 nvidia-smi를 실행할 수 없습니다." }
    }
}
Write-Host "단일 사용량 표본만으로 최적 worker 수를 결정하지 마십시오. 실제 문서를 처리하며 여러 번 측정하십시오."
