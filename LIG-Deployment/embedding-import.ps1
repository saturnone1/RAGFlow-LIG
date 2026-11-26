param(
    [Parameter(Mandatory)]
    [string]$Source
)

$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot 'image-identity.ps1')

function Get-Sha256Hex([string]$Path) {
    $stream = $null
    $sha256 = $null
    try {
        $stream = [IO.File]::OpenRead($Path)
        $sha256 = [Security.Cryptography.SHA256]::Create()
        return ([BitConverter]::ToString($sha256.ComputeHash($stream))).Replace("-", "").ToLowerInvariant()
    }
    finally {
        if ($null -ne $sha256) { $sha256.Dispose() }
        if ($null -ne $stream) { $stream.Dispose() }
    }
}

function Invoke-Docker([string[]]$Arguments) {
    $previous = $ErrorActionPreference
    $exitCode = 1
    try {
        $ErrorActionPreference = "Continue"
        & docker @Arguments 2>&1 | ForEach-Object { Write-Host $_ }
        $exitCode = $LASTEXITCODE
    } finally { $ErrorActionPreference = $previous }
    if ($exitCode -ne 0) { throw "docker failed with exit code $exitCode" }
}

function Invoke-DockerCapture([string[]]$Arguments, [switch]$AllowFailure) {
    $previous = $ErrorActionPreference
    $exitCode = 1
    $output = @()
    try {
        $ErrorActionPreference = "Continue"
        $output = @(& docker @Arguments 2>&1 | ForEach-Object { $_.ToString() })
        $exitCode = $LASTEXITCODE
    } finally { $ErrorActionPreference = $previous }
    if ($exitCode -ne 0 -and -not $AllowFailure) { throw "docker failed with exit code $exitCode" }
    return [pscustomobject]@{ ExitCode = $exitCode; Lines = $output }
}
$sourcePath = [IO.Path]::GetFullPath($Source)
$manifestPath = Join-Path $sourcePath "manifest.json"
$archivePath = Join-Path $sourcePath "lig-qwen3-embedding-images-0.6b.tar.gz"

foreach ($path in @($manifestPath, $archivePath)) {
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) { throw "Required embedding bundle file not found: $path" }
}

$manifest = Get-Content -LiteralPath $manifestPath -Raw -Encoding UTF8 | ConvertFrom-Json
if ($manifest.bundleFormat -ne 13) { throw "Unsupported air-gap bundle format: $($manifest.bundleFormat)" }
if (-not $manifest.embeddingIncluded) { throw "This bundle does not include the optional embedding archive." }
if ($manifest.embeddingModel -ne "Qwen/Qwen3-Embedding-0.6B") { throw "Unsupported embedding model: $($manifest.embeddingModel)" }

$expectedImages = @(
    "lig/qwen3-embedding-tei:0.6b-1",
    "lig/qwen3-embedding-adapter:0.6b-1"
)
if ((@($manifest.embeddingImages | Sort-Object) -join "`n") -ne (@($expectedImages | Sort-Object) -join "`n")) {
    throw "Manifest embedding image list is missing or unsupported."
}

$archiveRecord = $manifest.files | Where-Object { $_.file -eq "lig-qwen3-embedding-images-0.6b.tar.gz" } | Select-Object -First 1
if (-not $archiveRecord) { throw "Embedding image archive is absent from the manifest." }
if ((Get-Item -LiteralPath $archivePath).Length -ne [long]$archiveRecord.bytes) { throw "Embedding archive size mismatch." }
$actualHash = Get-Sha256Hex $archivePath
if ($actualHash -ne ([string]$archiveRecord.sha256).ToLowerInvariant()) { throw "Embedding archive SHA-256 mismatch." }

Invoke-Docker @("load", "--input", $archivePath)

foreach ($image in $expectedImages) {
    $expectedIdProperty = $manifest.embeddingImageIds.PSObject.Properties[$image]
    if (-not $expectedIdProperty) { throw "Embedding image ID is absent from the manifest: $image" }
    $inspect = Invoke-DockerCapture -Arguments @("image", "inspect", "--format", "{{.Id}}", $image) -AllowFailure
    $actualId = ([string]($inspect.Lines | Where-Object { $_ -match '^sha256:[0-9a-fA-F]{64}$' } | Select-Object -Last 1)).Trim()
    $expectedContent = if($manifest.embeddingImageContents){$manifest.embeddingImageContents.PSObject.Properties[$image]}else{$null}
    if ($inspect.ExitCode -ne 0 -or -not $expectedContent -or (Get-LigImageContent $image) -ne [string]$expectedContent.Value) {
        throw "Loaded embedding image ID does not match the manifest: $image"
    }
}

$secretFile = Join-Path $PSScriptRoot ".env.secret"
if (-not (Test-Path -LiteralPath $secretFile -PathType Leaf)) {
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot ".env.secret.example") -Destination $secretFile
    Write-Warning "Created LIG-Deployment\.env.secret from the example. Run install.ps1 or install-gpu.ps1 before using RAGFlow and replace its placeholder API key."
}

& (Join-Path $PSScriptRoot "lig-ragflow.ps1") embedding-start
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
& (Join-Path $PSScriptRoot "lig-ragflow.ps1") embedding-test
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
