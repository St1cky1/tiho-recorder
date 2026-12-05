"""Запуск: python -m tiho_stt (настройки — TIHO_STT_*, см. config.py)."""

from __future__ import annotations

import json
import logging
import signal
import sys
import threading
import time

from . import engines
from .config import from_env
from .server import build

_EXTRA = ("job_id", "audio_s", "took_s", "segments", "error", "model", "listen", "load_s")


class JSONFormatter(logging.Formatter):
    """Одна JSON-строка на событие, как у Go-сервисов. Только идентификаторы и числа."""

    def format(self, record: logging.LogRecord) -> str:
        out = {
            "time": time.strftime("%Y-%m-%dT%H:%M:%S", time.gmtime(record.created)) + "Z",
            "level": record.levelname,
            "service": "stt",
            "msg": record.getMessage(),
        }
        for key in _EXTRA:
            if hasattr(record, key):
                out[key] = getattr(record, key)
        return json.dumps(out, ensure_ascii=False)


def main() -> int:
    cfg = from_env()
    handler = logging.StreamHandler(sys.stdout)
    handler.setFormatter(JSONFormatter())
    # Сторонние библиотеки (faster-whisper, httpx) — только предупреждения: на DEBUG они могут вывести
    # фрагменты данных. TIHO_LOG_LEVEL управляет только своим логгером.
    logging.basicConfig(level=logging.WARNING, handlers=[handler], force=True)
    log = logging.getLogger("tiho_stt")
    log.setLevel(cfg.log_level)

    started = time.monotonic()
    log.info("loading model", extra={"model": cfg.model})
    engine = engines.load(cfg)
    log.info("model loaded", extra={"model": cfg.model, "load_s": round(time.monotonic() - started, 1)})

    server = build(engine, cfg)
    if server.add_insecure_port(cfg.listen) == 0:
        log.error("cannot listen", extra={"listen": cfg.listen})
        return 1
    server.start()
    log.info("listening", extra={"listen": cfg.listen, "model": cfg.model})

    stop = threading.Event()
    signal.signal(signal.SIGTERM, lambda *_: stop.set())
    signal.signal(signal.SIGINT, lambda *_: stop.set())
    stop.wait()
    log.info("shutting down")
    # Начатые распознавания получают время закончить; новые не принимаются.
    server.stop(grace=30).wait()
    return 0


if __name__ == "__main__":
    sys.exit(main())
