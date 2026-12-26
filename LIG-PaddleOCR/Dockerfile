ARG PYTHON_IMAGE=python:3.13-slim-bookworm
FROM ${PYTHON_IMAGE}

RUN apt-get update \
    && apt-get install --no-install-recommends -y curl libgl1 libglib2.0-0 \
    && rm -rf /var/lib/apt/lists/*

RUN pip install --no-cache-dir \
    "quart==0.20.0" \
    "numpy>=2.1.0,<2.4.0" \
    "pillow==12.3.0" \
    "pypdfium2==5.12.1" \
    "onnxruntime==1.23.2" \
    "rapidocr==3.8.1"

WORKDIR /opt/lig-paddleocr
COPY prefetch_models.py /opt/lig-paddleocr/prefetch_models.py
RUN python /opt/lig-paddleocr/prefetch_models.py

COPY app.py gpu_detection.py /opt/lig-paddleocr/

ENV PADDLEOCR_DEVICE=cpu \
    PADDLEOCR_INTERNAL_BASE_URL=http://paddleocr:8080 \
    PADDLEOCR_JOB_DIRECTORY=/tmp/lig-paddleocr-jobs \
    PADDLEOCR_RENDER_DPI=144 \
    PADDLEOCR_JOB_WORKERS=1 \
    PADDLEOCR_JOB_TTL_SECONDS=3600 \
    PADDLEOCR_MAX_UPLOAD_BYTES=0 \
    PADDLEOCR_MAX_PDF_PAGES=0 \
    PADDLEOCR_MAX_PENDING_JOBS=8 \
    PADDLEOCR_MIN_FREE_BYTES=536870912 \
    PADDLEOCR_MAX_PAGE_PIXELS=50000000 \
    PADDLEOCR_ESTIMATED_BYTES_PER_PIXEL=48 \
    PADDLEOCR_MEMORY_POLL_SECONDS=2

EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=5s --start-period=60s --retries=10 \
  CMD ["curl", "--fail", "--silent", "http://127.0.0.1:8080/health"]

ENTRYPOINT ["python", "/opt/lig-paddleocr/app.py"]
