# Aletheia UI

현재 `RAGFlow/` 소스는 공식 v1.1.0 위에 LIG 개선을 얹은 결과이며 `LIG-Migration/v1.1.0` 도구가 재현합니다. 이 디렉터리에는 v1.1.0 도구가 읽는 것만 남깁니다.

- `overlay/src/brand/{brand-login-shell.tsx,brand-logo.tsx,brand-video.tsx,brand.css,config.ts}`: 브랜드 코드
- `overlay/public/brand/`: 브랜드 로컬 자산. Aletheia 아이콘·워드마크·`favicon.ico`·`manifest.webmanifest`와 브랜드 가이드(`overlay/public/brand/README.md`), Pretendard·Montserrat 로컬 폰트와 OFL 라이선스를 포함한다
- `assets-manifest.json`: 공식·자체 제작 자산의 출처, 다운로드 시점과 SHA-256

제품명은 Aletheia(알레테이아)이고 `config.ts`가 정의한다. 전역 라이트·다크 토큰은 `RAGFlow/web/tailwind.css`(`:root`, `.dark`)에 있고 `LIG-Migration/v1.1.0/patches.json`에 기록된다. 기존 LIG 서명 PNG는 로그인 푸터 구석에만 쓰고, RAGFlow 로고 이미지는 화면에서 뺐다(푸터에 "Powered by RAGFlow" 글자만 남긴다).

v0.27.2 이미지 빌드 전용이던 `Dockerfile`, `Dockerfile.gpu`, `patches/`, `scripts/`와 그 외 `overlay/`는 삭제했습니다. v0.27.2 소스와 빌드 정의는 태그 `archive/ragflow-v0.27.2-9a3c29a`에서, 1.0.0 이식 정본은 태그 `release/ragflow-v1.0.0-lig-canonical`에서 복구합니다.
