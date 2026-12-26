# 폐쇄망 점검 결과

2026-12-26에 WSL Rocky Linux의 k3s에서 서버 이미지 `lig/ragflow:v1.1.0-lig.2`를 검증한다. 실행 중인 관리 MCP와 PaddleOCR은 변경 대상이 아니므로 기존 `lig.1`을 유지한다. 이미지 빌드 시에는 인터넷이 필요하다.

## 정적 점검

| 대상 | 결과와 조치 |
| --- | --- |
| 홈 | 상단 서명과 환영 제목, 캐러셀, 슬라이드 조회 코드와 JSON을 제거했다. 사이드바의 LIG 로고와 최근 항목, 컴파일·수집 파이프라인·워크플로 템플릿을 유지한다. |
| 웹 리소스 | Pretendard와 Montserrat는 /brand/fonts, Inter는 번들 자산이다. GitHub 별 수 자동 조회와 GitCode의 문서 분할 예시 이미지 로드를 제거했다. 원격 아바타는 이니셜로 대체한다. HTML의 CSP가 외부 연결, 글꼴, 스크립트, 프레임과 이미지 로드를 제한한다. |
| 분석과 버전 | 웹에서 Google Fonts, Sentry, PostHog, GA 자동 초기화를 찾지 못했다. 도움말은 서버의 로컬 버전을 조회한다. 사용자가 클릭하는 문서·커뮤니티 링크는 인터넷이 없으면 연결되지 않는다. |
| Go 서버 | conf/all_models.json과 llm_factories.json을 사용한다. OpenTelemetry는 기본 비활성 상태다. Python 서버, NLTK, Tika, Chromium은 이 Go 서버의 기동 의존성이 아니다. Hugging Face 및 Transformers 오프라인 환경 변수를 지정했다. |
| 모델과 토크나이저 | Dockerfile이 DeepDOC ORT, cl100k_base, BGE·Qwen·E5 토크나이저를 의존성 이미지에서 복사한다. internal/tokenizer/bpe_loader.go는 로컬 BPE 표를 읽으며 누락 시 오류를 반환한다. 새 모델의 가중치와 외부 서비스는 포함되지 않는다. |
| 외부 연동 | 웹 검색, 원격 데이터 소스, SaaS 모델, 원격 스킬, OAuth 등 인터넷 의존 기능에는 내부 대체 서비스와 별도 허용 정책이 필요하다. 이 정책에서는 외부 및 다른 네임스페이스의 모델 서버도 차단한다. |

## 통신 제한

[검증 정책](internal-egress.yaml)은 lig-ragflow의 모든 파드에 적용된다. 같은 네임스페이스의 파드 및 kube-system의 DNS TCP/UDP 53만 허용한다. API 파드에서 정책 적용 전 https://example.com HEAD 요청은 HTTP 200이었다. 적용 후 DNS 이름 해석은 성공했고 외부 HTTPS 연결은 실패했다(curl 7, HTTP 000). 동일 시점 내부 웹 서비스는 HTTP 200으로 응답했다. k3s 설정과 호스트 방화벽은 변경하지 않았다.

## 한국어 검증

[용어집](TERMS.ko.md)과 [공식 원본 누락 목록](../LIG-Migration/v1.1.0/ko-missing.md)을 참조한다. 최초 접속 언어는 한국어이며 명시적으로 선택한 언어를 유지한다. 기존 브라우저의 저장된 영어 설정은 자동으로 바뀌지 않는다. CI에서 영어와 한국어의 전체 키 경로를 비교한다. 번역 키 동등성이 모든 런타임 문구의 번역 품질을 보장하지는 않는다. 서버에서 반환하는 자유 형식 진단문, 외부 공급자 오류, 템플릿 내부 프롬프트는 원문이 남을 수 있다.
