"""gRPC-сервер SpeechToTextService (proto/stt/v1)."""

from __future__ import annotations

import logging
import threading
import time
from collections.abc import Iterator
from concurrent import futures

import grpc
import numpy as np

from stt.v1 import stt_pb2, stt_pb2_grpc

from .config import Config
from .engines import Engine

log = logging.getLogger("tiho_stt")

SAMPLE_RATE = 16000
BYTES_PER_SAMPLE = 2


class SpeechToText(stt_pb2_grpc.SpeechToTextServiceServicer):
    def __init__(self, engine: Engine, cfg: Config) -> None:
        self._engine = engine
        self._max_bytes = cfg.max_audio_seconds * SAMPLE_RATE * BYTES_PER_SAMPLE
        self._slots = threading.BoundedSemaphore(cfg.concurrency)

    def Transcribe(  # noqa: N802 — имя из контракта
        self, request_iterator: Iterator[stt_pb2.TranscribeRequest], context: grpc.ServicerContext
    ) -> Iterator[stt_pb2.TranscribeResponse]:
        first = next(request_iterator, None)
        if first is None or first.WhichOneof("payload") != "config":
            context.abort(grpc.StatusCode.INVALID_ARGUMENT, "first message must be config")
        cfg = first.config
        if cfg.encoding != stt_pb2.AUDIO_ENCODING_PCM_S16LE or cfg.sample_rate_hz != SAMPLE_RATE:
            context.abort(grpc.StatusCode.INVALID_ARGUMENT, "only PCM_S16LE at 16000 Hz is supported")

        buf = bytearray()
        for req in request_iterator:
            if req.WhichOneof("payload") != "audio":
                context.abort(grpc.StatusCode.INVALID_ARGUMENT, "config must be sent once, first")
            buf.extend(req.audio)
            if len(buf) > self._max_bytes:
                context.abort(grpc.StatusCode.RESOURCE_EXHAUSTED, "audio is longer than the server limit")
        samples = len(buf) // BYTES_PER_SAMPLE
        if samples == 0:
            context.abort(grpc.StatusCode.INVALID_ARGUMENT, "audio is empty")

        audio = np.frombuffer(bytes(buf[: samples * BYTES_PER_SAMPLE]), dtype="<i2").astype(np.float32) / 32768.0
        del buf
        duration = samples / SAMPLE_RATE
        job = cfg.job_id or "-"

        # Ждём свободный слот: модель одна, параллельные распознавания на CPU только мешают друг другу.
        with self._slots:
            if not context.is_active():
                return
            started = time.monotonic()
            log.info("transcription started", extra={"job_id": job, "audio_s": round(duration, 1)})
            yield stt_pb2.TranscribeResponse(progress=stt_pb2.Progress(fraction=0.0))
            count = 0
            try:
                segments, language = self._engine.transcribe(audio, cfg.language or None)
                for seg in segments:
                    if not context.is_active():
                        log.info("transcription canceled by client", extra={"job_id": job})
                        return
                    count += 1
                    yield stt_pb2.TranscribeResponse(
                        segment=stt_pb2.Segment(start_seconds=seg.start, end_seconds=seg.end, text=seg.text)
                    )
                    fraction = min(max(seg.end / duration, 0.0), 1.0)
                    yield stt_pb2.TranscribeResponse(progress=stt_pb2.Progress(fraction=fraction))
            except Exception as exc:  # noqa: BLE001 — любой сбой модели клиенту отдаётся как INTERNAL
                # Только тип ошибки: в тексте исключения модели может оказаться фрагмент данных.
                log.error("transcription failed", extra={"job_id": job, "error": type(exc).__name__})
                context.abort(grpc.StatusCode.INTERNAL, "transcription failed")
            took = time.monotonic() - started
            log.info(
                "transcription done",
                extra={"job_id": job, "audio_s": round(duration, 1), "took_s": round(took, 1), "segments": count},
            )
            yield stt_pb2.TranscribeResponse(
                done=stt_pb2.TranscribeDone(language=language, model=self._engine.model_name, audio_seconds=duration)
            )


def build(engine: Engine, cfg: Config) -> grpc.Server:
    # Потоков больше, чем слотов: лишние запросы ждут слот, а не отказ в подключении.
    server = grpc.server(futures.ThreadPoolExecutor(max_workers=cfg.concurrency + 4))
    stt_pb2_grpc.add_SpeechToTextServiceServicer_to_server(SpeechToText(engine, cfg), server)
    return server
