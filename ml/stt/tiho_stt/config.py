"""Настройки из переменных окружения TIHO_STT_*."""

from __future__ import annotations

import os
from dataclasses import dataclass


@dataclass(frozen=True)
class Config:
    # Адрес gRPC. Локально только loopback: у сервиса нет авторизации. Контейнеры Docker Desktop
    # достают его через host.docker.internal. В Compose на сервере — 0.0.0.0 во внутренней сети.
    listen: str = "127.0.0.1:50051"
    engine: str = "faster-whisper"
    model: str = "large-v3-turbo"
    device: str = "auto"  # cpu | cuda | auto (на Mac — cpu)
    compute_type: str = "int8"
    beam_size: int = 5
    max_audio_seconds: int = 3 * 60 * 60
    concurrency: int = 1  # распознаваний одновременно; остальные запросы ждут
    # Резать сегменты по предложениям по времени слов: задача из разбора ссылается на точный момент («▶ 0:41»).
    # Стоит около 10–20 % времени распознавания.
    sentences: bool = True
    log_level: str = "INFO"


def _int(env: dict[str, str], key: str, default: int) -> int:
    raw = env.get(key, "").strip()
    if not raw:
        return default
    value = int(raw)
    if value <= 0:
        raise ValueError(f"{key} must be a positive integer")
    return value


def from_env(env: dict[str, str] | None = None) -> Config:
    env = dict(os.environ) if env is None else env
    d = Config()

    def s(key: str, default: str) -> str:
        return env.get(key, "").strip() or default

    return Config(
        listen=s("TIHO_STT_LISTEN", d.listen),
        engine=s("TIHO_STT_ENGINE", d.engine),
        model=s("TIHO_STT_MODEL", d.model),
        device=s("TIHO_STT_DEVICE", d.device),
        compute_type=s("TIHO_STT_COMPUTE_TYPE", d.compute_type),
        beam_size=_int(env, "TIHO_STT_BEAM_SIZE", d.beam_size),
        max_audio_seconds=_int(env, "TIHO_STT_MAX_AUDIO_SECONDS", d.max_audio_seconds),
        concurrency=_int(env, "TIHO_STT_CONCURRENCY", d.concurrency),
        sentences=s("TIHO_STT_SENTENCES", "1") not in ("0", "false", "no"),
        log_level=s("TIHO_LOG_LEVEL", d.log_level).upper(),
    )
