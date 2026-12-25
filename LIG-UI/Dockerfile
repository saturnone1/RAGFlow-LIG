ARG NODE_IMAGE=node:22-bookworm-slim@sha256:6c74791e557ce11fc957704f6d4fe134a7bc8d6f5ca4403205b2966bd488f6b3
ARG RAGFLOW_BASE_IMAGE=infiniflow/ragflow:v0.27.2@sha256:e6b3f1a185c0a70abb3a72e1092415df8c5c6a4fae0089545554f2936c4b27ab
FROM ${NODE_IMAGE} AS web-builder
WORKDIR /build/web
COPY RAGFlow/web/package.json RAGFlow/web/package-lock.json ./
RUN npm ci --ignore-scripts
COPY RAGFlow/web/ ./
COPY RAGFlow/docs/ /build/docs/
COPY LIG-UI/scripts/ /build/lig-ui/scripts/
COPY LIG-UI/patches/ /build/lig-ui/patches/
COPY LIG-UI/overlay/ /build/lig-ui/overlay/
RUN node --test /build/lig-ui/scripts/verify-typecheck-baseline.test.mjs \
    && node /build/lig-ui/scripts/verify-typecheck-baseline.mjs snapshot /tmp/ragflow-v0.27.2-ts-errors.json \
    && node /build/lig-ui/scripts/apply-overlay.mjs /build/web /build/lig-ui/overlay \
    && node /build/lig-ui/scripts/verify-typecheck-baseline.mjs check /tmp/ragflow-v0.27.2-ts-errors.json \
    && npx oxlint src/brand src/components/file-upload-dialog src/components/chunk-method-dialog src/pages/user-setting/setting-team src/pages/dataset/index.tsx src/pages/dataset/sidebar/index.tsx src/pages/dataset/setting/python/index.tsx \
    && npx jest src/brand/document-password.test.ts src/brand/ocr-selection.test.ts src/brand/client-ocr-devices.test.tsx src/brand/dataset-access.test.tsx src/pages/dataset/setting/python/form-schema.test.ts --no-cache --runInBand --coverage=false \
    && npm run build

FROM ${RAGFLOW_BASE_IMAGE}
USER root
COPY LIG-Runtime/apply-runtime-patches.py /tmp/apply-lig-runtime-patches.py
COPY LIG-Runtime/patches/ /tmp/patches/
COPY LIG-Runtime/lig_runtime/ /ragflow/lig_runtime/
RUN python3 /tmp/apply-lig-runtime-patches.py /ragflow
RUN sed -i 's/client_max_body_size 1024M;/client_max_body_size 0;/' /etc/nginx/nginx.conf \
    && grep -q 'client_max_body_size 0;' /etc/nginx/nginx.conf
COPY --from=web-builder /build/web/dist/ /ragflow/web/dist/
WORKDIR /ragflow
ENTRYPOINT ["/ragflow/.venv/bin/python", "-m", "lig_runtime.container_entrypoint"]
