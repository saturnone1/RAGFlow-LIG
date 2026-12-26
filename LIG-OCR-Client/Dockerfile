# 개인 OCR 실행기는 서버와 같은 Go 바이너리(ragflow_server --personal-ocr)입니다.
# 서버 이미지의 진입점(entrypoint.sh)과 DeepDOC 모델을 그대로 쓰고 기본 인자만 바꿉니다.
ARG RUNTIME_IMAGE=lig/ragflow:v1.1.0-lig.3
FROM ${RUNTIME_IMAGE}
CMD ["--personal-ocr", "--config", "/state/client.json"]
