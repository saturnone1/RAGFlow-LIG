[CmdletBinding(SupportsShouldProcess)]
param(
    [string]$ServerIP,
    [string]$Hostname = 'ragflow.example.internal',
    [switch]$Remove,
    [string]$HostsPath = "$env:SystemRoot\System32\drivers\etc\hosts"
)
$ErrorActionPreference = 'Stop'
if ($Hostname -notmatch '^(?=.{1,253}$)[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?$') { throw '호스트 이름만 입력하십시오. URL·포트는 허용되지 않습니다.' }
$parsedIP = $null
if (-not $Remove -and (-not [Net.IPAddress]::TryParse($ServerIP, [ref]$parsedIP) -or [Net.IPAddress]::IsLoopback($parsedIP) -or $parsedIP.Equals([Net.IPAddress]::Any) -or $parsedIP.Equals([Net.IPAddress]::IPv6Any))) { throw '실제 배포 서버의 IPv4 또는 IPv6 주소를 지정하십시오.' }
$resolvedHosts = [IO.Path]::GetFullPath($HostsPath)
$systemHosts = [IO.Path]::GetFullPath("$env:SystemRoot\System32\drivers\etc\hosts")
if ($resolvedHosts -eq $systemHosts) {
    $principal = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
    if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw '클라이언트 PC에서 관리자 PowerShell로 실행하십시오.' }
}
$bytes = [IO.File]::ReadAllBytes($resolvedHosts)
$encoding = [Text.Encoding]::Default
$offset = 0
if ($bytes.Length -ge 3 -and $bytes[0] -eq 239 -and $bytes[1] -eq 187 -and $bytes[2] -eq 191) { $encoding = New-Object Text.UTF8Encoding($true); $offset = 3 }
elseif ($bytes.Length -ge 2 -and $bytes[0] -eq 255 -and $bytes[1] -eq 254) { $encoding = [Text.Encoding]::Unicode; $offset = 2 }
elseif ($bytes.Length -ge 2 -and $bytes[0] -eq 254 -and $bytes[1] -eq 255) { $encoding = [Text.Encoding]::BigEndianUnicode; $offset = 2 }
else {
    try { $strictUtf8 = New-Object Text.UTF8Encoding($false,$true); $null=$strictUtf8.GetString($bytes); $encoding=New-Object Text.UTF8Encoding($false) }
    catch [Text.DecoderFallbackException] { $encoding=[Text.Encoding]::Default }
}
$original = $encoding.GetString($bytes, $offset, $bytes.Length - $offset)
$newline = if ($original.Contains("`r`n")) { "`r`n" } else { "`n" }
$marker = '# LIG-RAGFlow managed'
$lines = @($original -split '\r?\n')
$kept = New-Object 'System.Collections.Generic.List[string]'
foreach ($line in $lines) {
    $fields = @(($line -split '#',2)[0].Trim() -split '\s+')
    $matchesHost = $fields.Count -gt 1 -and $Hostname -in $fields[1..($fields.Count - 1)]
    if ($matchesHost) {
        if (-not $line.TrimEnd().EndsWith($marker) -or $fields.Count -ne 2) { throw "기존 hosts 항목과 충돌합니다. 해당 줄을 먼저 확인하십시오: $Hostname" }
        continue
    }
    $kept.Add($line)
}
if (-not $Remove) {
    if ($kept.Count -gt 0 -and $kept[$kept.Count-1] -eq '') { $kept.RemoveAt($kept.Count-1) }
    $kept.Add("$($parsedIP.ToString())`t$Hostname $marker")
    $kept.Add('')
}
$updated = $kept -join $newline
if ($updated -eq $original) { Write-Host '변경할 내용이 없습니다.'; return }
if ($PSCmdlet.ShouldProcess($resolvedHosts, "$Hostname 등록/제거 및 원본 백업")) {
    Copy-Item -LiteralPath $resolvedHosts -Destination ($resolvedHosts + '.lig-backup-' + (Get-Date -Format 'yyyyMMddHHmmssfff'))
    [IO.File]::WriteAllText($resolvedHosts, $updated, $encoding)
    if ($resolvedHosts -eq $systemHosts) { & ipconfig.exe /flushdns | Out-Null }
    Write-Host "완료: https://$Hostname (인증서 신뢰 설정은 별도입니다)"
}
