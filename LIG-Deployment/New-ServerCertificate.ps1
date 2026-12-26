#requires -Version 7.0
[CmdletBinding()]
param([string]$Hostname='ragflow.example.internal',[string]$OutputDirectory=(Join-Path $PSScriptRoot 'tls-new'))
$ErrorActionPreference='Stop'
if($Hostname -notmatch '^(?=.{1,253}$)[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$'){throw '호스트 이름 또는 IPv4 주소만 지정하십시오.'}
$null=New-Item -ItemType Directory -Force -Path $OutputDirectory
$directory=(Resolve-Path -LiteralPath $OutputDirectory).Path
$certificatePath=Join-Path $directory 'tls.crt'
$keyPath=Join-Path $directory 'tls.key'
if((Test-Path -LiteralPath $certificatePath) -or (Test-Path -LiteralPath $keyPath)){throw '기존 인증서/개인키는 덮어쓰지 않습니다. 새 폴더를 지정하십시오.'}
$rsa=[Security.Cryptography.RSA]::Create(3072)
try{
    $request=[Security.Cryptography.X509Certificates.CertificateRequest]::new(
        [Security.Cryptography.X509Certificates.X500DistinguishedName]::new("CN=$Hostname"),
        $rsa,[Security.Cryptography.HashAlgorithmName]::SHA256,[Security.Cryptography.RSASignaturePadding]::Pkcs1)
    $names=[Security.Cryptography.X509Certificates.SubjectAlternativeNameBuilder]::new()
    $address=$null
    if([Net.IPAddress]::TryParse($Hostname,[ref]$address)){$names.AddIpAddress($address)}else{$names.AddDnsName($Hostname)}
    $request.CertificateExtensions.Add($names.Build())
    $request.CertificateExtensions.Add([Security.Cryptography.X509Certificates.X509BasicConstraintsExtension]::new($true,$true,0,$true))
    $usage=[Security.Cryptography.X509Certificates.X509KeyUsageFlags]::DigitalSignature -bor [Security.Cryptography.X509Certificates.X509KeyUsageFlags]::KeyEncipherment -bor [Security.Cryptography.X509Certificates.X509KeyUsageFlags]::KeyCertSign -bor [Security.Cryptography.X509Certificates.X509KeyUsageFlags]::CrlSign
    $request.CertificateExtensions.Add([Security.Cryptography.X509Certificates.X509KeyUsageExtension]::new($usage,$true))
    $serverAuth=[Security.Cryptography.OidCollection]::new()
    $null=$serverAuth.Add([Security.Cryptography.Oid]::new('1.3.6.1.5.5.7.3.1'))
    $request.CertificateExtensions.Add([Security.Cryptography.X509Certificates.X509EnhancedKeyUsageExtension]::new($serverAuth,$false))
    $certificate=$request.CreateSelfSigned([DateTimeOffset]::UtcNow.AddMinutes(-5),[DateTimeOffset]::UtcNow.AddDays(365))
    [IO.File]::WriteAllText($certificatePath,$certificate.ExportCertificatePem()+"`n",[Text.UTF8Encoding]::new($false))
    [IO.File]::WriteAllText($keyPath,$rsa.ExportPkcs8PrivateKeyPem()+"`n",[Text.UTF8Encoding]::new($false))
    Write-Host $certificate.GetCertHashString([Security.Cryptography.HashAlgorithmName]::SHA256)
}finally{$rsa.Dispose()}
if($env:OS -eq 'Windows_NT'){
    $account=[Security.Principal.WindowsIdentity]::GetCurrent().Name
    & icacls $directory '/inheritance:r' '/grant:r' "${account}:(OI)(CI)F" '*S-1-5-18:(OI)(CI)F' | Out-Null
    if($LASTEXITCODE -ne 0){throw '서버 개인키 ACL 설정 실패'}
}
Write-Host '출력된 SHA-256과 tls.crt만 클라이언트에 전달하십시오. tls.key는 전달하지 마십시오.'
Write-Host 'Configure-Company.ps1 -CertificateFile <tls.crt> -PrivateKeyFile <tls.key> 로 서버에 적용하십시오.'
