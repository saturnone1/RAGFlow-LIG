ARG RUNTIME_IMAGE=lig/ragflow-ui:v0.27.2-4
FROM ${RUNTIME_IMAGE}
COPY app.py certificates.py registration.py /opt/lig-ocr-client/
WORKDIR /ragflow
ENV PYTHONPATH=/ragflow HF_HUB_OFFLINE=1 TRANSFORMERS_OFFLINE=1
EXPOSE 42320
ENTRYPOINT ["/ragflow/.venv/bin/python", "/opt/lig-ocr-client/app.py"]
