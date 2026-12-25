# 실제 네트워크나 자격증명을 사용하지 않는 등록 스크립트 계약 검사입니다.
$ErrorActionPreference='Stop'
$global:ligTestProviders=@()
$global:ligTestInstances=@{}
$global:ligTestModels=@()
$global:ligTestDefaults=0
function global:Read-Host {
    param($Prompt,[switch]$AsSecureString)
    $value=if($Prompt -match '임베딩'){'synthetic-embedding'}elseif($Prompt -match 'gateway'){'synthetic-gateway'}else{'synthetic-user'}
    ConvertTo-SecureString $value -AsPlainText -Force
}
function global:Invoke-RestMethod {
    param($Uri,$Method,$Headers,$TimeoutSec,$ContentType,$Body)
    try {
    $path=([Uri]$Uri).AbsolutePath -replace '^/api/v1/',''
    $bodyObject=if($Body){[Text.Encoding]::UTF8.GetString($Body)|ConvertFrom-Json}else{$null}
    if($path -eq 'providers' -and $Method -eq 'GET'){return @{code=0;data=@($global:ligTestProviders|ForEach-Object{@{name=$_}})}}
    if($path -eq 'providers' -and $Method -eq 'PUT'){$global:ligTestProviders+= $bodyObject.provider_name;return @{code=0}}
    if($path -match '^providers/([^/]+)/instances$'){
        $provider=[Uri]::UnescapeDataString($matches[1])
        if($Method -eq 'GET'){return @{code=0;data=@($global:ligTestInstances[$provider])}}
        if($Method -eq 'POST'){
            if($Headers.Authorization -ne 'Bearer synthetic-user'){throw 'Wrong RAGFlow identity credential'}
            if($bodyObject.model_info[0].model_type -contains 'embedding' -and $bodyObject.api_key -ne 'synthetic-embedding'){throw 'Embedding credential was mixed with gateway credential'}
            if($provider -eq 'PaddleOCR' -and $bodyObject.api_key.paddleocr_access_token -ne 'synthetic-gateway'){throw 'Wrong OCR credential'}
            if($bodyObject.model_info[0].model_type -isnot [Array]){throw 'model_type must be an array'}
            if(-not $bodyObject.model_info[0].max_tokens){throw 'max_tokens missing'}
            if($provider -eq 'PaddleOCR' -and $bodyObject.api_key.paddleocr_api_mode -ne 'company-image'){throw 'wrong OCR contract'}
            $global:ligTestInstances[$provider]=@($global:ligTestInstances[$provider])+@{instance_name=$bodyObject.instance_name}
            $global:ligTestModels+=@{instance_name=$bodyObject.instance_name;model_id=$bodyObject.instance_name}
            return @{code=0}
        }
    }
    if($path -eq 'models'){return @{code=0;data=$global:ligTestModels}}
    if($path -eq 'models/default' -and $Method -eq 'PATCH'){$global:ligTestDefaults++;return @{code=0}}
    throw "Unexpected API: $Method $path"
    } catch { Write-Host "MOCK_FAILURE: $($_.Exception.Message)"; throw }
}
try{
    & (Join-Path $PSScriptRoot 'Register-CompanyModels.ps1') -SetDefaults
    if($global:ligTestModels.Count -ne 7 -or $global:ligTestDefaults -ne 2){throw 'Expected 7 enabled models and 2 defaults'}
    & (Join-Path $PSScriptRoot 'Register-CompanyModels.ps1')
    if($global:ligTestModels.Count -ne 7){throw 'Existing models were overwritten or duplicated'}
    Write-Host 'PASS: exact registry, separate credentials, array model types, defaults, disabled VL, idempotent registration'
}finally{
    Remove-Item Function:\Read-Host,Function:\Invoke-RestMethod -ErrorAction SilentlyContinue
}
