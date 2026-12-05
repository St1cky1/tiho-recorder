"""Движки распознавания. Сервер работает с любым объектом с интерфейсом Engine."""

from __future__ import annotations

from collections.abc import Iterator
from dataclasses import dataclass
from typing import Protocol

import numpy as np

from .config import Config


@dataclass(frozen=True)
class Segment:
    start: float
    end: float
    text: str


class Engine(Protocol):
    model_name: str

    def transcribe(self, audio: np.ndarray, language: str | None) -> tuple[Iterator[Segment], str]:
        """Распознаёт аудио: float32, 16 кГц, моно, от -1 до 1.

        Возвращает ленивый итератор сегментов по возрастанию времени и язык речи (заданный или определённый).
        """
        ...


class FasterWhisperEngine:
    """faster-whisper (CTranslate2): встроенный VAD (Silero) режет тишину, таймкоды сегментов из коробки.

    Модель скачивается с Hugging Face при первом запуске в кэш (~/.cache/huggingface). Аудио при этом
    никуда не отправляется.
    """

    def __init__(self, cfg: Config) -> None:
        from faster_whisper import WhisperModel  # тяжёлый импорт: только когда движок выбран

        self.model_name = cfg.model
        self._beam_size = cfg.beam_size
        self._model = WhisperModel(cfg.model, device=cfg.device, compute_type=cfg.compute_type)

    def transcribe(self, audio: np.ndarray, language: str | None) -> tuple[Iterator[Segment], str]:
        segments, info = self._model.transcribe(
            audio,
            language=language,
            beam_size=self._beam_size,
            vad_filter=True,
            # Без опоры на предыдущий текст модель реже зацикливается на длинных записях.
            condition_on_previous_text=False,
        )

        def gen() -> Iterator[Segment]:
            for s in segments:
                text = s.text.strip()
                if text:
                    yield Segment(start=float(s.start), end=float(s.end), text=text)

        return gen(), info.language


def load(cfg: Config) -> Engine:
    if cfg.engine == "faster-whisper":
        return FasterWhisperEngine(cfg)
    raise ValueError(f"unknown TIHO_STT_ENGINE: {cfg.engine!r} (supported: faster-whisper)")
