param(
    [string]$RagFlowImage = "lig/ragflow:v1.1.0-lig.1",
    [string]$PaddleOcrImage = "",
    [string]$McpImage = "lig/ragflow-mcp:v1.1.0-lig.1"
)

$ErrorActionPreference = "Stop"

function Invoke-Docker([string[]]$Arguments) {
    $dockerExecutable = (Get-Command docker -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
    $previousErrorActionPreference = $ErrorActionPreference
    $dockerExitCode = 1
    try {
        $ErrorActionPreference = "Continue"
        & $dockerExecutable @Arguments 2>&1 | ForEach-Object { Write-Host $_ }
        $dockerExitCode = $LASTEXITCODE
    }
    finally {
        $ErrorActionPreference = $previousErrorActionPreference
    }
    if ($dockerExitCode -ne 0) {
        throw "docker failed with exit code $dockerExitCode"
    }
}

function Invoke-ContainerPython([string]$Image, [string]$Program, [string[]]$Environment = @()) {
    $encodedProgram = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($Program))
    $arguments = @("run", "--rm")
    foreach ($entry in $Environment) {
        $arguments += @("--env", $entry)
    }
    $arguments += @(
        "--entrypoint", "/ragflow/.venv/bin/python",
        $Image,
        "-c", "import base64; exec(base64.b64decode('$encodedProgram'))"
    )
    Invoke-Docker $arguments
}

foreach ($image in @($RagFlowImage, $PaddleOcrImage, $McpImage) | Where-Object { $_ }) {
    Invoke-Docker @("image", "inspect", "--format", "{{.Id}}", $image)
}

# 공식 v1.1.0 Go 서버 바이너리와 마이그레이션 진입점이 이미지에 있는지 확인합니다.
Invoke-Docker @("run", "--rm", "--entrypoint", "/ragflow/bin/ragflow_server", $RagFlowImage, "--version")
Invoke-Docker @("run", "--rm", "--entrypoint", "/ragflow/bin/ragflow_server", $RagFlowImage, "--help")

$ocrProgram = @'
import sys
from pathlib import Path

sys.path.insert(0, "/opt/lig-paddleocr")
import app

assert app.DETECTION_MODEL_PATH.name == "ch_PP-OCRv5_det_mobile.onnx"
assert app.RECOGNITION_MODEL_PATH.name == "korean_PP-OCRv5_rec_mobile.onnx"
assert any(0xAC00 <= ord(character) <= 0xD7A3 for character in app.recognition_characters)
assert app.DEFAULT_RENDER_DPI == 144
assert app._pdf_render_scale(1000, 1000, 144) == 2.0
assert app._pdf_render_scale(1000, 1000, 216) == 3.0
assert app.MAX_UPLOAD_BYTES == 0
assert app.MAX_PDF_PAGES == 0
assert any(rule.rule == "/api/v2/ocr/jobs/<job_id>" and "DELETE" in rule.methods for rule in app.app.url_map.iter_rules())
assert app.OcrJobCanceled
assert app.DEVICE == "cpu"
assert all(providers[0] == "CPUExecutionProvider" for providers in app.OCR_SESSION_PROVIDERS.values())
app_source = Path(app.__file__).read_text(encoding="utf-8")
assert 'PADDLEOCR_DEVICE' in app_source
assert 'CUDAExecutionProvider' in app_source
for marker in ("ensure_paddleocr_vl_from_env", "ensure_paddleocr_from_env"):
    assert marker in app_source, f"missing PaddleOCR provisioning marker: {marker}"
scale = app._pdf_render_scale(app.MAX_PAGE_PIXELS, 2, 144)
assert scale < 1.0
assert app.MAX_PAGE_PIXELS * 2 * scale * scale <= app.MAX_PAGE_PIXELS + 1
print("PaddleOCR Korean model and PDF pixel-scaling checks passed.")
'@
if ($PaddleOcrImage) {
    Invoke-ContainerPython -Image $PaddleOcrImage -Program $ocrProgram -Environment @(
        "PADDLEOCR_INTERNAL_TOKEN=build-verification-token"
    )
}

Invoke-Docker @("run", "--rm", "--entrypoint", "dotnet", $McpImage, "--list-runtimes")
Write-Host "CPU image verification passed."
