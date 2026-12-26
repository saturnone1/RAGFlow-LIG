param(
    [string]$Namespace = "lig-ragflow",
    [string]$Name = "lig-ragflow-secrets"
)

$ErrorActionPreference = "Stop"

function New-RandomValue([int]$Bytes = 32) {
    $buffer = [byte[]]::new($Bytes)
    [Security.Cryptography.RandomNumberGenerator]::Fill($buffer)
    return [Convert]::ToBase64String($buffer)
}

if (-not (Get-Command kubectl -CommandType Application -ErrorAction SilentlyContinue)) {
    throw "kubectl을 찾을 수 없습니다."
}

& kubectl get namespace $Namespace 2>$null | Out-Null
if ($LASTEXITCODE -ne 0) {
    & kubectl create namespace $Namespace | Out-Host
    if ($LASTEXITCODE -ne 0) { throw "namespace 생성 실패: $Namespace" }
}

# 이미 Secret이 있으면 기존 값을 그대로 두고, 없는 첫 관리자 비밀번호만 채웁니다.
# 조회 실패는 "없음"이 아닙니다. NotFound일 때만 새로 만들고, 그 밖의 오류는 중단합니다.
$existing = & kubectl --namespace $Namespace get secret $Name -o "jsonpath={.data.DEFAULT_SUPERUSER_PASSWORD}" 2>&1
$secretExists = $LASTEXITCODE -eq 0
if (-not $secretExists) {
    if (($existing | Out-String) -notmatch "NotFound") {
        throw "Secret 조회 실패(없음이 아님): $Namespace/$Name. 기존 Secret을 덮어쓰지 않도록 중단합니다."
    }
}
if ($secretExists) {
    if ([string]::IsNullOrEmpty($existing)) {
        $patch = @{ stringData = @{ DEFAULT_SUPERUSER_PASSWORD = (New-RandomValue) } } | ConvertTo-Json -Compress
        $patchFile = New-TemporaryFile
        try {
            [IO.File]::WriteAllText($patchFile.FullName, $patch, [Text.UTF8Encoding]::new($false))
            & kubectl --namespace $Namespace patch secret $Name --type merge --patch-file $patchFile.FullName | Out-Null
            if ($LASTEXITCODE -ne 0) { throw "Secret 갱신 실패" }
        }
        finally { Remove-Item -LiteralPath $patchFile.FullName -Force }
        Write-Host "기존 Secret에 첫 관리자 비밀번호(DEFAULT_SUPERUSER_PASSWORD)를 추가했습니다. 다른 값은 바꾸지 않았습니다."
    }
    else {
        Write-Host "기존 Secret을 유지했습니다: $Namespace/$Name"
    }
    return
}

$mysqlPassword = New-RandomValue
$minioPassword = New-RandomValue
$secret = [ordered]@{
    apiVersion = "v1"
    kind = "Secret"
    metadata = [ordered]@{ name = $Name; namespace = $Namespace }
    type = "Opaque"
    stringData = [ordered]@{
        MYSQL_PASSWORD = $mysqlPassword
        MYSQL_ROOT_PASSWORD = $mysqlPassword
        MINIO_USER = "rag_flow"
        MINIO_ROOT_USER = "rag_flow"
        MINIO_PASSWORD = $minioPassword
        MINIO_ROOT_PASSWORD = $minioPassword
        REDIS_PASSWORD = New-RandomValue
        PADDLEOCR_INTERNAL_TOKEN = New-RandomValue
        PADDLEOCR_VL_INTERNAL_TOKEN = New-RandomValue
        DEFAULT_SUPERUSER_PASSWORD = New-RandomValue
        LIG_DOCUMENT_PASSWORD_KEY_ID = "primary"
        LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS = ""
    }
}

$json = $secret | ConvertTo-Json -Depth 6 -Compress
$json | & kubectl create -f -
if ($LASTEXITCODE -ne 0) { throw "Secret 생성 실패" }
Write-Host "Secret을 생성했습니다: $Namespace/$Name"
Write-Host "재해 복구를 위해 Kubernetes Secret을 암호화된 관리 저장소에 백업하십시오."
