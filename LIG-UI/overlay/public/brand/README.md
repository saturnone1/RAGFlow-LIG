# Aletheia (알레테이아) Brand Identity Guide

## 1. 브랜드 의미
**Aletheia (ALETHEIA · 알레테이아)**는 그리스 신화에서 진리·드러남(*unconcealment*, ἀλήθεια)을 상징하는 여신의 이름에서 유래한 LIG 사내 지식·RAG 플랫폼의 공식 제품명입니다.

심볼 마크는 두 개의 접힌 문서·페이지 레이어가 기하학적인 **A** 형태를 이루고, 상단의 정교한 프리즘 다이아몬드 빛줄기와 내부의 수평 답변 바를 통해 방대한 사내 문서 속에서 검증된 진리와 근거가 명료하게 드러나는 순간을 표현합니다.

## 2. 컬러 팔레트

### Light Mode (기본)
| 역할 | HEX | 용도 |
| --- | --- | --- |
| Primary (LIG Navy) | `#002F6D` | 주 브랜드 마크, 핵심 액션, 강조 테두리 |
| Accent / Link | `#02348B` | 링크, 프리즘 스파크, 포커스·활성 표시 |
| Background | `#F5F7FA` | 앱 기본 배경 |
| Card / Surface | `#FFFFFF` | 카드, 모달, 입력 패널 |
| Body Text | `#17263D` | 본문 및 제목 텍스트 |
| Border | `#D0D3D4` / `#D8E0EA` | 구분선 및 카드 외곽선 |
| Success | `#22634F` | 완료, 정상 상태 |
| Warning | `#805317` | 주의, 경고 상태 |
| Destructive | `#A13747` | 오류, 삭제, 위험 액션 |
| Info | `#335D86` | 안내, 보조 상태 |

### Dark Mode
| 역할 | HEX | 용도 |
| --- | --- | --- |
| Background | `#101926` | 다크 앱 기본 배경 |
| Card / Surface | `#192536` | 다크 카드, 사이드바 패널 |
| Body Text | `#F2F6FF` | 다크 본문 텍스트 |
| Primary | `#A9C9F1` | 다크 강조색, 역상 프리즘 포인트 |
| Muted Text | `#B8C6DA` | 다크 보조 텍스트 |

## 3. 타이포그래피
- **워드마크**: `Montserrat Bold (700)`, 대문자 `ALETHEIA`, 자간 `+0.12em`
- **국문·UI 본문**: `Pretendard` (400 / 500 / 600 / 700), 로컬 WOFF2 번들 사용
- 폐쇄망 운영을 위해 외부 Google Fonts·CDN 요청을 금지하며 `/brand/fonts/` 로컬 번들만 사용합니다.

## 4. 최소 크기 및 여백 (Clearspace)
- **최소 크기**:
  - 파비콘·소형 아이콘: `16px × 16px` (`aletheia-icon.svg` / `favicon.ico`)
  - UI 내 심볼 마크: `24px × 24px` 이상
  - 워드마크 결합형(Lockup): 가로 `120px` 이상
- **여백 (Clearspace)**: 심볼 높이의 `25%` (`0.25H`) 이상을 사방 보호 여백으로 유지합니다.

## 5. 사용 금지 사항 (Don'ts)
1. 그라디언트, 네온 글로우, 드롭 섀도우 등 과도한 장식 효과를 마크에 적용하지 않습니다.
2. 마크의 종횡비를 변형하거나 회전·기울이기(skew)하지 않습니다.
3. 지정된 LIG Navy / White / `#A9C9F1` / 단색(`currentColor`) 외 임의의 원색을 적용하지 않습니다.
4. 기존 LIG Defense & Aerospace 공식 서명(`lig-signature-blue.png`, `lig-signature-white.png`)은 원본 그대로 유지하며, 변형·재조합·삭제하지 않습니다. 서명은 로그인 푸터 또는 사이드바 하단 코너에만 작게 배치합니다.

## 6. 자산 목록
- `aletheia-mark.svg` — 기본 컬러 심볼 마크 (라이트 배경용)
- `aletheia-mark-inverse.svg` — 역상 심볼 마크 (다크/네이비 배경용)
- `aletheia-mark-mono.svg` — 단색 심볼 마크 (`currentColor`)
- `aletheia-icon.svg` — 라운드 스퀘어 앱 아이콘 (`#002F6D` 배경)
- `aletheia-lockup.svg` / `aletheia-lockup-inverse.svg` — 심볼 + 아웃라인 처리한 `ALETHEIA` 워드마크(외부 폰트 의존 없음)
- `aletheia-icon-{48,96,180,192,512}.png` — 앱·PWA·Apple Touch PNG 아이콘
- `favicon.ico` — 16 / 32 / 48px 멀티 사이즈 파비콘
- `manifest.webmanifest` — 웹 앱 매니페스트
- `fonts/` — Pretendard (400/500/600/700) 및 Montserrat (400/600/700) WOFF2·OFL 로컬 번들
- `lig-signature-blue.png`, `lig-signature-white.png`, `company-hero.mp4`, `company-hero-poster.jpg` — 기존 LIG 공식 자산 (원본 유지)

## 7. 적용 위치 (RAG-LIG 웹)
- 파비콘·PWA: `web/index.html`이 `/brand/favicon.ico`, `aletheia-icon.svg`, `aletheia-icon-180.png`을 지정하고 `manifest.webmanifest`을 연결합니다.
- 제품 로고: 사이드바(`BrandMark` + 워드마크), 로그인 셸·관리자 메뉴·검색 홈(`BrandLockup`), 임베드 헤더(`BrandMark`), 채팅 아바타 기본 이미지(`aletheia-icon.svg`).
- 다크 모드에서는 `aletheia-mark-inverse.svg`로 바뀝니다.
- 전역 라이트·다크 토큰은 `web/tailwind.css`(`:root`, `.dark`)에 정의되어 있으며 브랜드 코드는 `web/src/brand/`에서 참조합니다.
