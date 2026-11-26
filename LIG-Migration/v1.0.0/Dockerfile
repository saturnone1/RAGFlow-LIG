FROM infiniflow/ragflow:v1.0.0@sha256:ed8dff41a7530ed8fb037fe7479a7c535429d42fa8d00aec28b54bcbc056934d AS runtime
# 원본의 모델 파일과 이전 UI 청크는 최종 레이어에도 남기지 않습니다.
RUN ["rm", "-r", "--", "/ragflow/internal/rag/res/deepdoc", "/ragflow/web/dist"]
COPY --chmod=755 bin/ragflow_server /ragflow/bin/ragflow_server
COPY web/dist /ragflow/web/dist
COPY conf/models /ragflow/conf/models
COPY internal/rag/res/ner.json internal/rag/res/synonym.json /ragflow/internal/rag/res/

FROM scratch
# 삭제 레이어만 추가하면 모델이 반입 tar에 남으므로 정리된 파일 트리만 복사합니다.
COPY --from=runtime / /
ENV PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
USER root
WORKDIR /ragflow
# 셸 평가·템플릿 치환 없이 각 컨테이너가 Go 모드를 직접 실행합니다.
ENTRYPOINT ["/ragflow/bin/ragflow_server"]
CMD ["--api", "--config", "/ragflow/conf/service_conf.yaml"]
