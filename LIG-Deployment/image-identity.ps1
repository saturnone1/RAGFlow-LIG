function Get-LigImageContent([string]$Image) {
    $raw = & docker image inspect $Image
    if ($LASTEXITCODE -ne 0) { throw "이미지를 조회할 수 없습니다: $Image" }
    $item = @($raw | ConvertFrom-Json)[0]
    # 플랫폼과 모든 filesystem diff ID 및 실행 설정을 검사합니다.
    # image/index/config digest를 같은 종류의 ID라고 가정하지 않습니다.
    $identity = [ordered]@{ os=$item.Os; architecture=$item.Architecture; variant=$item.Variant; layers=@($item.RootFS.Layers); config=[ordered]@{} }
    foreach ($key in @('User','Env','Entrypoint','Cmd','WorkingDir','Labels','ExposedPorts','Volumes','Healthcheck','StopSignal','Shell','OnBuild')) {
        $value = $item.Config.$key
        if ($value -is [pscustomobject]) {
            $sorted = [ordered]@{}
            foreach ($property in ($value.PSObject.Properties | Sort-Object Name)) { $sorted[$property.Name]=$property.Value }
            $value = $sorted
        }
        $identity.config[$key] = $value
    }
    $json = $identity | ConvertTo-Json -Depth 30 -Compress
    $sha = [Security.Cryptography.SHA256]::Create()
    try { return ([BitConverter]::ToString($sha.ComputeHash([Text.Encoding]::UTF8.GetBytes($json)))).Replace('-','').ToLowerInvariant() }
    finally { $sha.Dispose() }
}
