# LIG AI Knowledge Hub UI

현재 `RAGFlow/` 소스는 공식 v1.1.0 위에 LIG 개선을 얹은 결과이며 `LIG-Migration/v1.1.0` 도구가 재현합니다. 이 디렉터리에서 v1.1.0 도구가 읽는 것은 `overlay/src/brand/{brand-login-shell.tsx,brand-logo.tsx,brand-video.tsx,brand.css,config.ts}`, `overlay/public/brand/`, 그리고 자산 출처를 기록한 `assets-manifest.json` 뿐입니다. 나머지 `Dockerfile`, `Dockerfile.gpu`, `patches/`, `scripts/`와 위 파일을 제외한 `overlay/`는 v0.27.2 이미지 빌드 전용이며 v1.1.0 `RAGFlow/web`에는 적용되지 않습니다(해시 검증에서 실패). v0.27.2 소스는 태그 `archive/ragflow-v0.27.2-9a3c29a`에서 복구합니다.

아래 설명은 그 v0.27.2 이미지 빌드에 대한 것입니다. 공식 RAGFlow v0.27.2의 `RAGFlow/` 원본은 보존합니다. 브랜드 UI와 사용자·팀 접근 범위 표시를 별도로 빌드하고, 실행 이미지에만 `LIG-Runtime/patches`의 검증된 변경을 적용합니다. 런타임 보강에는 암호 문서 처리, OCR 프로파일 분리, 공유 DB 설정 전파, 소유자 설정 권한, 작업 취소·재인계, 임베딩 시간 제한과 진행률, MCP 사용자 캐시 분리, 경량 조회가 포함됩니다.

## 빌드

저장소 루트에서 실행합니다.

```powershell
docker build -f LIG-UI/Dockerfile -t lig/ragflow-ui:v0.27.2-1 .
```

또는 배포 도우미를 사용합니다.

```powershell
.\LIG-Deployment\lig-ragflow.ps1 ui-build
```

GPU 전용 이미지는 CPU UI 이미지 위에 ONNX Runtime 1.23.2용 CUDA 12.8·cuDNN 9 라이브러리를 고정 버전으로 추가합니다. GPU RAGFlow와 PaddleOCR 이미지를 함께 빌드하려면 CPU UI와 OCR 빌드 후 다음 명령을 실행합니다.

```powershell
.\LIG-Deployment\lig-ragflow.ps1 gpu-build
```

빌드는 대상 RAGFlow 프런트와 런타임 파일의 SHA-256을 검사합니다. 업스트림 버전이 바뀌면 오버레이와 런타임 패치를 재검토하기 전까지 실패하는 것이 정상입니다.

업스트림 v0.27.2 전체 `type-check`에는 기존 오류가 있습니다. 빌드는 공식 오류 집합을 기준선으로 기록한 뒤 오버레이가 새 TypeScript 오류를 추가하면 실패합니다. 변경 영역의 oxlint, 데이터셋 설정 회귀 테스트와 production Vite 빌드도 통과해야 하며 Node와 최종 RAGFlow 베이스 이미지는 digest로 고정합니다.

## 구조

- `overlay/`: 임시 프런트 복사본에 추가·교체되는 브랜드 코드와 자산
- `patches/`: 원본·결과 해시와 UI 변경 명세
- `scripts/apply-overlay.mjs`: 전체 파일 검증 후 UI 변경 적용
- `../LIG-Runtime/apply-runtime-patches.py`: 공식 이미지에만 적용되는 버전 고정 런타임 패치
- `assets-manifest.json`: 공식 자산의 출처, 다운로드 시점과 SHA-256
- `Dockerfile`: 공식 이미지 위에 브랜드 `web/dist`와 제한된 런타임 패치를 적용하는 빌드
- `Dockerfile.gpu`: CPU UI 이미지 위에 고정된 CUDA 12.8·cuDNN 9 사용자 공간 런타임을 추가하는 빌드

이 Compose는 LIG 실행기를 사용하는 전용 이미지가 필요하므로 공식 이미지 태그로만 바꾸면 기동하지 않습니다. 버전 업그레이드 전의 이미지 태그와 환경설정을 보관하고, DB·Infinity 형식이 변경된 업그레이드를 되돌릴 때는 업그레이드 전 일관된 볼륨 백업도 함께 복원하십시오. 컨테이너 태그만 이전 버전으로 바꾸어 DB를 역방향으로 변환하지 마십시오.
