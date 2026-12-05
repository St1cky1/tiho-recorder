"""Протокол сервера на фейковом движке: модели не нужны, данные вымышленные."""

from __future__ import annotations

from collections.abc import Iterator

import grpc
import numpy as np
import pytest

from stt.v1 import stt_pb2, stt_pb2_grpc
from tiho_stt.config import Config, from_env
from tiho_stt.engines import Segment
from tiho_stt.server import build


class FakeEngine:
    model_name = "fake-1"

    def __init__(self, fail: bool = False) -> None:
        self.fail = fail
        self.seen: list[tuple[int, str | None, float]] = []

    def transcribe(self, audio: np.ndarray, language: str | None) -> tuple[Iterator[Segment], str]:
        self.seen.append((len(audio), language, float(np.max(np.abs(audio)))))
        if self.fail:
            raise RuntimeError("model crashed on: секретный текст")
        duration = len(audio) / 16000

        def gen() -> Iterator[Segment]:
            yield Segment(0.0, duration / 2, "Купить хлеб")
            yield Segment(duration / 2, duration, "и позвонить маме")

        return gen(), language or "ru"


@pytest.fixture
def make_stub():
    servers = []

    def make(engine, **cfg):
        config = Config(listen="127.0.0.1:0", **cfg)
        server = build(engine, config)
        port = server.add_insecure_port("127.0.0.1:0")
        server.start()
        servers.append(server)
        channel = grpc.insecure_channel(f"127.0.0.1:{port}")
        return stt_pb2_grpc.SpeechToTextServiceStub(channel)

    yield make
    for s in servers:
        s.stop(grace=None)


def config_msg(**kw) -> stt_pb2.TranscribeRequest:
    base = dict(encoding=stt_pb2.AUDIO_ENCODING_PCM_S16LE, sample_rate_hz=16000, language="ru", job_id="rec-1")
    base.update(kw)
    return stt_pb2.TranscribeRequest(config=stt_pb2.TranscribeConfig(**base))


def tone(seconds: float, amplitude: float = 0.5) -> bytes:
    t = np.arange(int(seconds * 16000)) / 16000
    return (np.sin(2 * np.pi * 440 * t) * amplitude * 32767).astype("<i2").tobytes()


def chunks(data: bytes, size: int = 65536) -> Iterator[stt_pb2.TranscribeRequest]:
    for i in range(0, len(data), size):
        yield stt_pb2.TranscribeRequest(audio=data[i : i + size])


def test_transcribes_stream(make_stub):
    engine = FakeEngine()
    stub = make_stub(engine)
    audio = tone(4.0)
    responses = list(stub.Transcribe(iter([config_msg(), *chunks(audio)])))

    kinds = [r.WhichOneof("event") for r in responses]
    assert kinds[0] == "progress" and kinds[-1] == "done"
    segments = [r.segment for r in responses if r.WhichOneof("event") == "segment"]
    assert [s.text for s in segments] == ["Купить хлеб", "и позвонить маме"]
    assert segments[1].end_seconds == pytest.approx(4.0)
    fractions = [r.progress.fraction for r in responses if r.WhichOneof("event") == "progress"]
    assert fractions == sorted(fractions) and fractions[-1] == pytest.approx(1.0)
    done = responses[-1].done
    assert (done.language, done.model) == ("ru", "fake-1")
    assert done.audio_seconds == pytest.approx(4.0)
    # Аудио дошло целиком и правильно масштабировано в float32.
    samples, language, peak = engine.seen[0]
    assert samples == 64000 and language == "ru" and peak == pytest.approx(0.5, abs=0.01)


def test_empty_language_means_autodetect(make_stub):
    engine = FakeEngine()
    stub = make_stub(engine)
    list(stub.Transcribe(iter([config_msg(language=""), *chunks(tone(1.0))])))
    assert engine.seen[0][1] is None


@pytest.mark.parametrize(
    "messages",
    [
        pytest.param(lambda: [*chunks(tone(1.0))], id="no config"),
        pytest.param(lambda: [config_msg(sample_rate_hz=44100), *chunks(tone(1.0))], id="wrong rate"),
        pytest.param(lambda: [config_msg(encoding=stt_pb2.AUDIO_ENCODING_UNSPECIFIED)], id="no encoding"),
        pytest.param(lambda: [config_msg()], id="empty audio"),
        pytest.param(lambda: [config_msg(), config_msg()], id="config twice"),
    ],
)
def test_rejects_invalid_requests(make_stub, messages):
    stub = make_stub(FakeEngine())
    with pytest.raises(grpc.RpcError) as err:
        list(stub.Transcribe(iter(messages())))
    assert err.value.code() == grpc.StatusCode.INVALID_ARGUMENT


def test_rejects_audio_over_limit(make_stub):
    stub = make_stub(FakeEngine(), max_audio_seconds=2)
    with pytest.raises(grpc.RpcError) as err:
        list(stub.Transcribe(iter([config_msg(), *chunks(tone(3.0))])))
    assert err.value.code() == grpc.StatusCode.RESOURCE_EXHAUSTED


def test_engine_failure_is_internal_without_details(make_stub, caplog):
    stub = make_stub(FakeEngine(fail=True))
    with pytest.raises(grpc.RpcError) as err:
        list(stub.Transcribe(iter([config_msg(), *chunks(tone(1.0))])))
    assert err.value.code() == grpc.StatusCode.INTERNAL
    assert "секретный" not in (err.value.details() or "")
    assert "секретный" not in caplog.text


def test_config_from_env():
    cfg = from_env({"TIHO_STT_MODEL": "small", "TIHO_STT_CONCURRENCY": "2", "TIHO_LOG_LEVEL": "debug"})
    assert (cfg.model, cfg.concurrency, cfg.log_level, cfg.listen) == ("small", 2, "DEBUG", "127.0.0.1:50051")
    with pytest.raises(ValueError):
        from_env({"TIHO_STT_BEAM_SIZE": "0"})


def test_split_sentences():
    from tiho_stt.engines import Word, split_sentences

    words = [
        Word(0.0, 0.4, " Купить"), Word(0.4, 0.9, " хлеб."), Word(1.2, 1.6, " А"), Word(1.6, 2.0, " в"),
        Word(2.0, 2.6, " пятницу?"), Word(3.0, 3.5, " «Позвонить"), Word(3.5, 4.0, " маме!»"),
        Word(4.1, 4.5, " и"), Word(4.5, 5.0, " всё"),
    ]
    got = [(s.start, s.end, s.text) for s in split_sentences(words)]
    assert got == [
        (0.0, 0.9, "Купить хлеб."),
        (1.2, 2.6, "А в пятницу?"),
        (3.0, 4.0, "«Позвонить маме!»"),
        (4.1, 5.0, "и всё"),
    ]
    assert split_sentences([]) == []
    assert from_env({"TIHO_STT_SENTENCES": "0"}).sentences is False
