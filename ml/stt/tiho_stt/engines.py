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


@dataclass(frozen=True)
class Word:
    start: float
    end: float
    text: str  # как у whisper: с пробелом в начале


# Конец предложения: точка, восклицательный или вопросительный знак, многоточие (и закрывающие кавычки после).
_SENTENCE_END = ".!?…"
_TRAILING = "\"'»)]”"


def split_sentences(words: list[Word]) -> list[Segment]:
    """Режет слова сегмента на предложения: у каждого свои начало и конец.

    Whisper отдаёт сегменты до 30 секунд; задача, сказанная в середине, иначе ссылалась бы на начало сегмента.
    """
    out: list[Segment] = []
    current: list[Word] = []
    for w in words:
        current.append(w)
        if w.text.strip().rstrip(_TRAILING)[-1:] in tuple(_SENTENCE_END):
            out.append(_join(current))
            current = []
    if current:
        out.append(_join(current))
    return [s for s in out if s.text]


def _join(words: list[Word]) -> Segment:
    return Segment(start=words[0].start, end=words[-1].end, text="".join(w.text for w in words).strip())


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
        self._sentences = cfg.sentences
        self._model = WhisperModel(cfg.model, device=cfg.device, compute_type=cfg.compute_type)

    def transcribe(self, audio: np.ndarray, language: str | None) -> tuple[Iterator[Segment], str]:
        segments, info = self._model.transcribe(
            audio,
            language=language,
            beam_size=self._beam_size,
            vad_filter=True,
            # Без опоры на предыдущий текст модель реже зацикливается на длинных записях.
            condition_on_previous_text=False,
            word_timestamps=self._sentences,
        )

        def gen() -> Iterator[Segment]:
            for s in segments:
                if self._sentences and s.words:
                    words = [Word(float(w.start), float(w.end), w.word) for w in s.words]
                    yield from split_sentences(words)
                    continue
                text = s.text.strip()
                if text:
                    yield Segment(start=float(s.start), end=float(s.end), text=text)

        return gen(), info.language


def load(cfg: Config) -> Engine:
    if cfg.engine == "faster-whisper":
        return FasterWhisperEngine(cfg)
    raise ValueError(f"unknown TIHO_STT_ENGINE: {cfg.engine!r} (supported: faster-whisper)")
