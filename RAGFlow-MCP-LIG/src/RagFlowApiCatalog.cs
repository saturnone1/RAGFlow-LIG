public static class RagFlowApiCatalog
{
    public const string Version = "RAGFlow v1.1.0";

    public static object Describe() => new
    {
        scope = "/api/v1",
        version = Version,
        coverage = "All /api/v1 routes of the RAGFlow Go server are callable through the generic tools; the catalog lists the routes the server registers.",
        guidance = new[]
        {
            "Search and chat listing belong to the official RAGFlow MCP (ragflow_retrieval, ragflow_list_datasets, ragflow_list_chats); this server manages datasets, documents, parsing, and chunks.",
            "Use rag_flow_api_request for JSON and text responses.",
            "Use upload_rag_flow_api_files for multipart upload endpoints.",
            "Use download_rag_flow_api_response for documents, attachments, audio, and other binary responses.",
            "Pass a relativePath beginning with api/v1/. Query strings may be included.",
            "Requests other than GET and HEAD require RAGFLOW_WRITES_ENABLED=true.",
            "Local downloads require RAGFLOW_FILE_WRITES_ENABLED=true.",
            "Completion endpoints must use stream=false; SSE must be consumed directly from RAGFlow.",
            "Chunk list items expose the text as content; content_with_weight is not returned.",
            "Chat and dataset parser modes 6 and 7 no longer exist.",
            "Ingestion task and parser configs have no output_format field."
        },
        categories = new Dictionary<string, string[]>
        {
            ["datasets"] =
            [
                "POST|GET|DELETE /api/v1/datasets", "GET|PUT /api/v1/datasets/{dataset_id}",
                "GET /api/v1/datasets/{dataset_id}/graph", "POST /api/v1/retrieval",
                "POST /api/v1/datasets/search", "POST /api/v1/datasets/{dataset_id}/search",
                "GET /api/v1/datasets/tags/aggregation", "GET /api/v1/datasets/metadata/flattened",
                "GET /api/v1/datasets/{dataset_id}/embedding-migration", "POST /api/v1/datasets/{dataset_id}/embedding-migration/{migration_id}/cancel",
                "POST /api/v1/datasets/{dataset_id}/embedding/check", "GET /api/v1/datasets/{dataset_id}/compilation/status",
                "HEAD|GET /api/v1/datasets/{dataset_id}/artifacts", "GET /api/v1/datasets/{dataset_id}/artifacts/topics",
                "GET /api/v1/datasets/{dataset_id}/artifacts/alteration", "GET /api/v1/datasets/{dataset_id}/artifacts/graph",
                "GET /api/v1/datasets/{dataset_id}/artifacts/structure", "GET|PUT /api/v1/datasets/{dataset_id}/artifacts/{page_type}/{slug}",
                "GET /api/v1/datasets/{dataset_id}/navigation", "GET /api/v1/datasets/{dataset_id}/navigation/{name}/children",
                "HEAD|GET|DELETE /api/v1/datasets/{dataset_id}/skills", "GET|DELETE /api/v1/datasets/{dataset_id}/skills/{skill_kwd}",
                "GET /api/v1/datasets/{dataset_id}/ingestions", "GET /api/v1/datasets/{dataset_id}/ingestions/summary",
                "GET /api/v1/datasets/{dataset_id}/ingestions/{log_id}", "GET /api/v1/datasets/{dataset_id}/ingestions/{log_id}/progress",
                "GET /api/v1/datasets/{dataset_id}/ingestions/{log_id}/messages",
                "GET|PUT /api/v1/datasets/{dataset_id}/metadata/config", "GET /api/v1/datasets/{dataset_id}/metadata/summary",
                "POST /api/v1/datasets/{dataset_id}/metadata/update"
            ],
            ["documents_and_chunks"] =
            [
                "POST|GET|DELETE /api/v1/datasets/{dataset_id}/documents", "GET|PATCH /api/v1/datasets/{dataset_id}/documents/{document_id}",
                "POST /api/v1/datasets/{dataset_id}/documents/parse", "POST /api/v1/datasets/{dataset_id}/documents/stop",
                "POST /api/v1/datasets/{dataset_id}/documents/batch-update-status", "POST /api/v1/datasets/{dataset_id}/documents/apply-parser-config",
                "PATCH /api/v1/datasets/{dataset_id}/documents/metadatas", "PUT /api/v1/datasets/{dataset_id}/documents/{document_id}/metadata/config",
                "POST|GET|PATCH|DELETE /api/v1/datasets/{dataset_id}/documents/{document_id}/chunks",
                "GET|PATCH /api/v1/datasets/{dataset_id}/documents/{document_id}/chunks/{chunk_id}",
                "POST|DELETE /api/v1/datasets/{dataset_id}/chunks",
                "GET|DELETE /api/v1/datasets/{dataset_id}/documents/{document_id}/structure/graph", "GET /api/v1/datasets/{dataset_id}/documents/{document_id}/structure/claims",
                "GET|PUT|DELETE /api/v1/datasets/ingestion/tasks",
                "GET /api/v1/documents", "POST /api/v1/documents/upload", "POST /api/v1/documents/ingest",
                "GET|PUT|DELETE /api/v1/documents/{document_id}", "GET /api/v1/documents/{document_id}/preview", "GET /api/v1/documents/{document_id}/thumbnail",
                "GET /api/v1/documents/{document_id}/images/{image_id}", "GET /api/v1/documents/images/{image_id}",
                "GET /api/v1/documents/artifact/{filename}", "GET /api/v1/thumbnails"
            ],
            ["chats_and_sessions"] =
            [
                "POST|GET|DELETE /api/v1/chats", "GET|PUT|PATCH|DELETE /api/v1/chats/{chat_id}", "GET /api/v1/chats/{chat_id}/agentic-rag",
                "POST|GET|DELETE /api/v1/chats/{chat_id}/sessions", "GET|PATCH /api/v1/chats/{chat_id}/sessions/{session_id}",
                "POST /api/v1/chat/completions", "POST /api/v1/openai/{chat_id}/chat/completions",
                "DELETE /api/v1/chats/{chat_id}/sessions/{session_id}/messages/{msg_id}",
                "PUT /api/v1/chats/{chat_id}/sessions/{session_id}/messages/{msg_id}/feedback",
                "POST /api/v1/chat/audio/speech", "POST /api/v1/chat/audio/transcription", "POST /api/v1/chat/mindmap", "POST /api/v1/chat/recommendation"
            ],
            ["public_bots"] =
            [
                "POST /api/v1/chatbots/{dialog_id}/completions", "GET /api/v1/chatbots/{dialog_id}/info",
                "POST /api/v1/agentbots/{agent_id}/completions", "GET /api/v1/agentbots/{agent_id}/inputs", "GET /api/v1/agentbots/{agent_id}/logs/{message_id}",
                "POST /api/v1/searchbots/ask", "POST /api/v1/searchbots/retrieval", "POST /api/v1/searchbots/related-questions",
                "GET /api/v1/searchbots/detail", "POST /api/v1/searchbots/mindmap"
            ],
            ["agents"] =
            [
                "POST|GET /api/v1/agents", "GET|PUT|DELETE /api/v1/agents/{canvas_id}",
                "POST /api/v1/agents/{canvas_id}/run", "POST /api/v1/agents/{canvas_id}/publish", "POST /api/v1/agents/{canvas_id}/reset",
                "POST|GET|DELETE /api/v1/agents/{canvas_id}/sessions", "GET|DELETE /api/v1/agents/{canvas_id}/sessions/{session_id}",
                "POST /api/v1/tasks/{session_id}/cancel", "POST /api/v1/agents/chat/completions",
                "GET /api/v1/agents/{canvas_id}/versions", "GET|PATCH|DELETE /api/v1/agents/{canvas_id}/versions/{version_id}", "POST /api/v1/agents/{canvas_id}/versions/{version_id}/apply",
                "GET /api/v1/agents/versions", "GET /api/v1/agents/{canvas_id}/logs/{message_id}",
                "GET /api/v1/agents/download", "GET /api/v1/agents/templates", "GET /api/v1/agents/prompts", "GET /api/v1/agents/tags", "PUT /api/v1/agents/{canvas_id}/tags",
                "POST /api/v1/agents/{canvas_id}/upload", "GET /api/v1/agents/{canvas_id}/components/{component_id}/input-form",
                "POST /api/v1/agents/{canvas_id}/components/{component_id}/debug", "POST /api/v1/agents/test-db-connection",
                "GET|HEAD|POST|PUT|PATCH|DELETE /api/v1/agents/{canvas_id}/webhook", "GET /api/v1/agents/{canvas_id}/webhook/logs",
                "POST|DELETE /api/v1/agents/{canvas_id}/webhook/credentials",
                "GET /api/v1/agents/attachments/{attachment_id}/preview", "GET /api/v1/agents/attachments/{attachment_id}/download",
                "GET /api/v1/pipelines", "GET /api/v1/pipelines/{id}", "GET /api/v1/components"
            ],
            ["memories"] =
            [
                "POST|GET /api/v1/memories", "GET|PUT|DELETE /api/v1/memories/{memory_id}", "GET /api/v1/memories/{memory_id}/config",
                "POST|GET /api/v1/messages", "GET /api/v1/messages/search", "PUT|DELETE /api/v1/messages/{memory_id}:{message_id}",
                "GET /api/v1/messages/{memory_id}:{message_id}/content"
            ],
            ["files"] =
            [
                "POST|GET|DELETE /api/v1/files", "GET /api/v1/files/{file_id}", "POST /api/v1/files/move",
                "GET /api/v1/files/{file_id}/parent", "GET /api/v1/files/{file_id}/ancestors", "POST /api/v1/files/link-to-datasets"
            ],
            ["search_apps_and_skills"] =
            [
                "POST|GET /api/v1/searches", "GET|PUT|DELETE /api/v1/searches/{search_id}", "POST /api/v1/searches/{search_id}/completions",
                "GET|POST /api/v1/skills/spaces", "GET|PUT|DELETE /api/v1/skills/spaces/{space_id}", "GET /api/v1/skills/space/by-folder",
                "GET|POST /api/v1/skills/config", "POST /api/v1/skills/search", "POST|DELETE /api/v1/skills/index", "POST /api/v1/skills/reindex"
            ],
            ["models_and_providers"] =
            [
                "GET|PATCH /api/v1/models", "GET|PATCH /api/v1/models/default", "GET|POST /api/v1/models/groups", "GET|DELETE /api/v1/models/groups/{group_id}",
                "POST|DELETE /api/v1/models/groups/{group_id}/model", "GET /api/v1/all-models", "GET /api/v1/all-models/{model_name}",
                "GET|PUT /api/v1/providers", "GET|DELETE /api/v1/providers/{provider}", "GET /api/v1/providers/{provider}/models",
                "GET /api/v1/providers/{provider}/models/{model_name}", "POST /api/v1/providers/{provider}/connection",
                "POST|GET|DELETE /api/v1/providers/{provider}/instances", "GET|PUT /api/v1/providers/{provider}/instances/{instance}",
                "GET /api/v1/providers/{provider}/instances/{instance}/balance", "GET /api/v1/providers/{provider}/instances/{instance}/connection",
                "GET /api/v1/providers/{provider}/instances/{instance}/tasks", "GET /api/v1/providers/{provider}/instances/{instance}/tasks/{task_id}",
                "GET|POST|DELETE /api/v1/providers/{provider}/instances/{instance}/models",
                "PATCH /api/v1/providers/{provider}/instances/{instance}/models/{model_name}",
                "POST /api/v1/chat/to-model", "POST /api/v1/embeddings", "POST /api/v1/rerank",
                "POST /api/v1/audio/transcriptions", "POST /api/v1/audio/speech", "POST /api/v1/file/ocr", "POST /api/v1/file/parse"
            ],
            ["mcp_connectors_and_channels"] =
            [
                "POST /api/v1/mcp", "POST|GET /api/v1/mcp/servers", "GET|PUT|DELETE /api/v1/mcp/servers/{mcp_id}",
                "POST /api/v1/mcp/servers/import", "POST /api/v1/mcp/servers/{mcp_id}/test",
                "POST|GET /api/v1/connectors", "GET /api/v1/connectors/sync-logs", "GET|PATCH|DELETE /api/v1/connectors/{connector_id}",
                "GET /api/v1/connectors/{connector_id}/logs", "POST /api/v1/connectors/{connector_id}/test", "POST /api/v1/connectors/{connector_id}/rebuild",
                "POST /api/v1/connectors/{connector_id}/resume-failed-sync",
                "POST|GET /api/v1/chat-channels", "GET|PATCH|DELETE /api/v1/chat-channels/{channel_id}",
                "GET /api/v1/chat-channels/{channel_id}/runtime",
                "POST /api/v1/connectors/google/oauth/web/start", "GET /api/v1/connectors/gmail/oauth/web/callback",
                "GET /api/v1/connectors/google-drive/oauth/web/callback", "POST /api/v1/connectors/google/oauth/web/result",
                "POST /api/v1/connectors/box/oauth/web/start", "GET /api/v1/connectors/box/oauth/web/callback", "POST /api/v1/connectors/box/oauth/web/result"
            ],
            ["compilation_plugins_and_observability"] =
            [
                "GET /api/v1/compilation-templates/builtins", "GET /api/v1/compilation-templates/wiki-presets",
                "GET|POST /api/v1/compilation-template-groups", "GET|PUT|DELETE /api/v1/compilation-template-groups/{group_id}",
                "GET /api/v1/plugin/tools", "GET|POST|PUT|DELETE /api/v1/langfuse/api-key", "GET|POST /api/v1/dify/retrieval", "GET /api/v1/dify/retrieval/health"
            ],
            ["authentication"] =
            [
                "POST /api/v1/auth/login", "POST /api/v1/auth/logout"
            ],
            ["teams_users_and_system"] =
            [
                "GET /api/v1/tenants", "PATCH /api/v1/tenants/{tenant_id}", "GET|POST|DELETE /api/v1/tenants/{tenant_id}/users",
                "GET|PATCH /api/v1/users/me", "GET|PATCH /api/v1/users/me/models", "POST /api/v1/users", "GET /api/v1/settings/enable-admin",
                "GET /api/v1/system/ping", "GET /api/v1/system/healthz", "GET /api/v1/system/version", "GET /api/v1/system/status",
                "GET /api/v1/system/config", "GET|PUT /api/v1/system/config/log", "GET /api/v1/system/doc-analyzers", "GET /api/v1/system/environments",
                "GET /api/v1/system/stats/chat", "GET /api/v1/system/stats/group", "GET /api/v1/system/stats/model",
                "GET|POST /api/v1/system/tokens", "DELETE /api/v1/system/tokens/{token}",
                "GET|POST /api/v1/system/keys", "DELETE /api/v1/system/keys/{key}",
                "GET /api/v1/system/hardware", "GET|PUT /api/v1/system/cores", "GET|PUT /api/v1/system/memory", "GET|PUT /api/v1/system/concurrency", "GET /api/v1/system/quota",
                "GET /api/v1/language", "GET /api/v1/recent-apps"
            ]
        }
    };
}
