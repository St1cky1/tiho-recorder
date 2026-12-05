# Сервис распознавания на CPU (сервер). Локально на Mac его удобнее запускать нативно: make stt-run.
# Модель скачивается при первом запуске в /models (том): образ без весов, веса не попадают в git и в слои.
FROM python:3.12-slim

ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 PIP_NO_CACHE_DIR=1 PIP_DISABLE_PIP_VERSION_CHECK=1 \
    HF_HOME=/models TIHO_STT_LISTEN=0.0.0.0:50051
WORKDIR /app

COPY pyproject.toml ./
COPY tiho_stt ./tiho_stt
COPY stt ./stt
RUN pip install '.[whisper]' \
    && useradd --uid 65532 --no-create-home --shell /usr/sbin/nologin nonroot \
    && mkdir -p /models && chown nonroot /models

USER nonroot
EXPOSE 50051
VOLUME /models
ENTRYPOINT ["python", "-m", "tiho_stt"]
