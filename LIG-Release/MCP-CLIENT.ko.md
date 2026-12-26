# MCP 클라이언트 설정 안내서 (공식 MCP + LIG 관리 MCP)

LIG 서버는 MCP 서버를 두 개 제공합니다. 에이전트의 역할에 맞는 서버만 등록하십시오.

| 서버 | 용도 | 도구 |
| --- | --- | --- |
| 공식 MCP (RAGFlow 내장, Go) | 검색·조회 | `ragflow_retrieval`, `ragflow_list_datasets`, `ragflow_list_chats` (모두 읽기 전용) |
| LIG 관리 MCP (`lig/ragflow-mcp`) | 운영·관리 | 데이터셋 생성·수정·삭제, 문서 업로드·수정·삭제, 파싱 시작·중지, 청크 보정, 처리 상태·실패 문서·단계별 시간, 파일 작업공간, 범용 `/api/v1` 호출 |

검색과 데이터셋·채팅 목록은 공식 MCP를 사용합니다. 관리 MCP에는 검색 도구가 없고 `list_rag_flow_datasets`도 제거되었습니다. 데이터셋 ID가 필요하면 공식 `ragflow_list_datasets` 또는 관리 MCP의 `list_rag_flow_dataset_summaries`를 사용합니다.

## 1. 주소

| 서버 | Compose (같은 PC) | Kubernetes |
| --- | --- | --- |
| 공식 MCP (독립 리스너, Streamable HTTP `/mcp`, SSE `/sse`) | `http://127.0.0.1:42303/mcp` | `<release>-internal` Service의 `9382` (내부 ClusterIP) |
| 공식 MCP (REST 포트 내장, `POST` 단일 요청) | `http://127.0.0.1:42301/api/v1/mcp` | 웹 도메인의 `/api/v1/mcp` |
| LIG 관리 MCP | `http://127.0.0.1:42306/mcp` | `<release>-mcp` Service의 `8080` 또는 관리 MCP Ingress |

공식 독립 리스너(`42303`)는 기본으로 `127.0.0.1`에만 게시됩니다. 다른 PC에서 접속해야 하면 `LIG-Deployment/.env.lig`(또는 운영자 환경 파일)의 `RAGFLOW_MCP_OFFICIAL_PORT=0.0.0.0:42303` 또는 사내 IP로 바꾸고 `lig-ragflow.ps1 start`로 다시 시작합니다. 외부에 노출할 때는 TLS를 종단하는 사내 리버스 프록시/Ingress를 앞에 두십시오. 브라우저성 요청은 `Origin`이 요청 `Host`와 같을 때만 허용되고, 컨테이너가 루프백이 아닌 주소에 바인딩되면 `Host` 검사는 적용되지 않으므로 프록시에서 허용 호스트를 제한하십시오. Kubernetes는 별도 Ingress 없이 내부 Service만 열며, 외부 공개가 필요하면 `<release>-internal`의 `9382`를 가리키는 Ingress를 클러스터 정책에 맞게 추가합니다.

공식 MCP 비활성화: Compose는 `docker-compose.lig.yml`의 `RAGFLOW_MCP_ENABLED`를 `"false"`로, Helm은 `--set ragflow.mcp.enabled=false`로 바꿉니다. REST 내장 `/api/v1/mcp`는 서버 기본 기능이라 별도 설정이 없습니다.

## 2. 인증과 키

- 두 서버 모두 요청마다 `Authorization: Bearer <개인 RAGFlow API 키>`를 요구합니다. 서버에는 공용 키를 저장하지 않습니다 (`RAGFLOW_MCP_LAUNCH_MODE=host`).
- 키는 RAGFlow 웹 UI의 개인 설정 → API에서 사용자별로 발급합니다.
- 한 개인 API 키로 두 서버가 모두 인증됩니다. 공식 MCP(`ResolveMCPUser`)와 REST(관리 MCP가 키를 그대로 전달하는 대상)는 같은 API 토큰 해석(`ResolveAPIToken`)을 사용합니다. 공식 MCP는 사용자 로그인 토큰도 받습니다. 코드로 확인한 내용이며 실서버 호출로 검증하지는 않았습니다.
- 잘못된 키로도 `initialize`와 `tools/list`는 성공하고 첫 도구 호출에서 거절됩니다. 관리 MCP는 이때 `isError` 결과로 "RAGFlow rejected the API key..." 메시지를 돌려줍니다.

### 권장 키 권한

RAGFlow 개인 API 키에는 범위(scope)가 없습니다. 키는 발급한 사용자와 같은 권한(소유 데이터셋, 팀 공유 데이터셋)을 가집니다. 따라서 역할별로 계정을 나누십시오.

| 에이전트 | 서버 | 계정/키 권장 |
| --- | --- | --- |
| 검색·질의 에이전트 | 공식 MCP만 | 조회 권한만 필요한 일반 팀원 계정의 키. 관리 MCP는 등록하지 않음 |
| 데이터셋·문서 운영 에이전트 | 공식 + 관리 MCP | 해당 데이터셋 소유자 계정의 별도 키. 공용 관리자 키를 쓰지 않음 |
| 읽기 전용 점검 | 관리 MCP | 관리 MCP를 `RAGFLOW_WRITES_ENABLED=false`로 별도 실행 |
| 팀·사용자 관리 | (전용 도구 없음) | 범용 `rag_flow_api_request`로만 가능하므로 소유자가 직접 사용하고 에이전트에 키를 주지 않음 |

키는 소스, Compose 파일, 공유 저장소에 기록하지 말고 클라이언트의 비밀 저장소나 환경변수로 전달하십시오. 퇴사·역할 변경 때는 UI에서 키를 삭제하면 두 서버 모두 즉시 거절합니다.

## 3. 클라이언트 설정 예

환경변수 `RAGFLOW_API_KEY`에 본인 키를 둡니다.

### Claude Code

```text
claude mcp add --transport http ragflow http://127.0.0.1:42303/mcp --header "Authorization: Bearer $RAGFLOW_API_KEY"
claude mcp add --transport http ragflow-admin http://127.0.0.1:42306/mcp --header "Authorization: Bearer $RAGFLOW_API_KEY"
```

### JSON 설정을 쓰는 클라이언트 (예: `.mcp.json`)

```json
{
  "mcpServers": {
    "ragflow": {
      "type": "http",
      "url": "http://127.0.0.1:42303/mcp",
      "headers": { "Authorization": "Bearer ${RAGFLOW_API_KEY}" }
    },
    "ragflow-admin": {
      "type": "http",
      "url": "http://127.0.0.1:42306/mcp",
      "headers": { "Authorization": "Bearer ${RAGFLOW_API_KEY}" }
    }
  }
}
```

검색 전용 에이전트는 `ragflow` 항목만 두십시오. 다른 PC에서는 `127.0.0.1`을 서버 주소(또는 TLS 프록시 도메인)로 바꿉니다.

## 4. 관리 MCP 사용 시 알아둘 점

- 목록 도구의 `pageSize`는 서버 상한인 100까지입니다.
- JSON·텍스트 응답이 `RAGFLOW_MAX_TEXT_RESPONSE_MB`(기본 4 MiB)를 넘으면 오류 대신 `truncated: true`, 안내 메시지와 앞부분 미리보기를 돌려줍니다. 더 작은 `pageSize`를 쓰거나 `page`로 나누어 조회하십시오.
- `create_rag_flow_dataset`은 `chunk_method` 대신 `parserId`(기본 `naive`)를 사용합니다. 설명은 생성 후 `update_rag_flow_dataset`으로 지정합니다.
- 파싱은 `POST /datasets/{id}/documents/parse`, 중지는 `POST /datasets/{id}/documents/stop`을 호출합니다.
- 실패 문서는 `run=FAILED`로 조회하며 단계별 시간은 `ingestions?log_type=file&document_id=`로 정확히 문서 하나를 조회합니다.
- 각 도구의 요청 경로·쿼리·본문 필드는 `RAGFlow-MCP-LIG/tests/contracts`가 `RAGFlow/` 소스(라우터와 핸들러 허용 목록)와 대조하며 CI에서 실행됩니다.
