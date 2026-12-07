"""Isolated child-process runner & worker for scanned PDF page OCR (任务206/A112).

Like ``docreader.preprocess_worker``, RapidOCR / ONNX Runtime MUST NOT run inside
the main gRPC server's worker threads: ONNX Runtime retains ~50 MiB of native C++
arena memory per thread that glibc ``malloc_trim`` cannot reclaim, violating the
idle-RSS invariant enforced by ``test_docreader_memory.py``. Running scanned-page
OCR in a bounded child process keeps the gRPC server's anonymous RSS flat and lets
idle children exit after ``WORKER_IDLE_SECONDS`` to return model memory to the OS.
"""

from __future__ import annotations

import atexit
import json
import logging
import os
import queue
import socket
import sys
import threading
import time

from dataclasses import replace
from docreader.config import CONFIG
from docreader.parser.image_preprocess import resolve_preferred_onnx_provider
from docreader.preprocess import (
    MAX_IMAGE_BYTES,
    WORKER_IDLE_SECONDS,
    PreprocessLimits,
    PreprocessRunner,
    _Channel,
    _Stopped,
)

logger = logging.getLogger(__name__)

_RUNNER_LOCK = threading.Lock()
_RUNNER: "ScannedOCRRunner | None" = None


def _env_positive_float(name: str) -> float | None:
    raw = os.environ.get(name)
    if raw is None or not str(raw).strip():
        return None
    try:
        val = float(str(raw).strip())
        return val if val > 0 else None
    except ValueError:
        return None


class ScannedOCRRunner(PreprocessRunner):
    """Multi-worker supervised child-process pool dedicated to scanned PDF line OCR."""

    def __init__(
        self,
        limits: PreprocessLimits,
        *,
        queue_timeout_seconds: float | None = None,
        infer_timeout_seconds: float | None = None,
    ):
        super().__init__(limits, worker_module="docreader.scanned_ocr_worker")
        self._queue_timeout_seconds = (
            queue_timeout_seconds
            if queue_timeout_seconds is not None and queue_timeout_seconds > 0
            else _env_positive_float("DOCREADER_SCANNED_OCR_QUEUE_TIMEOUT_SECONDS")
        )
        self._infer_timeout_seconds = (
            infer_timeout_seconds
            if infer_timeout_seconds is not None and infer_timeout_seconds > 0
            else _env_positive_float("DOCREADER_SCANNED_OCR_INFER_TIMEOUT_SECONDS")
        )

    def _effective_timeouts(self) -> tuple[float, float]:
        base = (
            float(self.limits.timeout_seconds)
            if self.limits.timeout_seconds and self.limits.timeout_seconds > 0
            else 30.0
        )
        q_to = (
            float(self._queue_timeout_seconds)
            if self._queue_timeout_seconds is not None and self._queue_timeout_seconds > 0
            else base
        )
        inf_to = (
            float(self._infer_timeout_seconds)
            if self._infer_timeout_seconds is not None and self._infer_timeout_seconds > 0
            else base
        )
        return q_to, inf_to

    def run_ocr(self, image_jpeg: bytes, *, page_index: int | None = None) -> list[dict]:
        queue_timeout, infer_timeout = self._effective_timeouts()
        worker = None
        reusable = False
        acquired = False
        inference_started = False
        page_label = f"page={page_index + 1}" if page_index is not None else "page=?"
        try:
            if self._closed.is_set():
                raise _Stopped("cancelled")
            if not image_jpeg or len(image_jpeg) > MAX_IMAGE_BYTES:
                return []

            # Phase 1: Wait for an idle worker slot using queue_timeout ONLY.
            # Never start the inference timer before a worker is actually acquired,
            # and never _discard a healthy worker on queue contention!
            wait_sec = max(0.05, min(60.0, queue_timeout))
            try:
                worker = self._idle.get(timeout=wait_sec)
            except queue.Empty:
                raise _Stopped("busy") from None
            acquired = True

            if self._closed.is_set():
                raise _Stopped("cancelled")

            if worker is not None and worker.process.poll() is not None:
                if not self._discard(worker):
                    acquired = False
                    raise _Stopped("worker_failed")
                worker = None

            # Phase 2: Worker acquired -> start fresh per-page inference deadline now!
            infer_deadline = time.monotonic() + infer_timeout
            if worker is None:
                worker = self._start_worker()
            check = self._supervisor(worker, None, infer_deadline)
            inference_started = True
            if not worker.ready:
                if worker.connection.recv_bytes(check=check) != b"ready":
                    raise _Stopped("worker_failed")
                worker.ready = True
            worker.connection.send_bytes(image_jpeg, check=check)
            raw_resp = worker.connection.recv_bytes(check=check)
            payload = json.loads(raw_resp.decode("utf-8"))
            status = payload.get("status", "failed")
            reusable = status not in ("memory_limit", "failed")
            if status == "ok":
                return payload.get("lines") or []
            logger.warning("ScannedOCRRunner non-ok status=%s (%s)", status, page_label)
            return []
        except _Stopped as exc:
            if acquired and not inference_started and worker is not None and worker.process.poll() is None and not self._closed.is_set():
                reusable = True
            logger.warning(
                "ScannedOCRRunner skipped %s (%s); consider raising DOCREADER_SCANNED_OCR_MAX_WORKERS (current=%d)",
                page_label,
                exc,
                self.limits.max_workers,
            )
            return []
        except Exception:
            if acquired and not inference_started and worker is not None and worker.process.poll() is None and not self._closed.is_set():
                reusable = True
            logger.warning("ScannedOCRRunner failed on %s; falling back to page image only", page_label, exc_info=True)
            return []
        finally:
            if acquired:
                if not reusable or self._closed.is_set():
                    reaped = self._discard(worker)
                    worker = None
                else:
                    reaped = True
                if reaped and not self._closed.is_set():
                    self._idle.put_nowait(worker)


def _get_runner() -> ScannedOCRRunner:
    global _RUNNER
    with _RUNNER_LOCK:
        if _RUNNER is None:
            base_limits = PreprocessLimits.from_config(CONFIG)
            pool_limits = replace(base_limits, max_workers=max(1, CONFIG.scanned_ocr_max_workers))
            _RUNNER = ScannedOCRRunner(pool_limits)
        return _RUNNER


def close_scanned_ocr_runner() -> None:
    """Shut down the global scanned-OCR worker child process if running."""
    global _RUNNER
    with _RUNNER_LOCK:
        runner = _RUNNER
        _RUNNER = None
    if runner is not None:
        runner.close()


atexit.register(close_scanned_ocr_runner)


def ocr_scanned_jpeg_isolated(image_jpeg: bytes, *, page_index: int | None = None) -> list[dict]:
    """Run red-seal suppression + deskew + RapidOCR outside the gRPC worker thread."""
    if not image_jpeg:
        return []
    if os.name == "posix":
        return _get_runner().run_ocr(image_jpeg, page_index=page_index)

    # Non-POSIX local development fallback (Windows host outside Docker)
    import cv2
    import numpy as np
    from docreader.parser.image_preprocess import ocr_scanned_page_lines

    bgr = cv2.imdecode(np.frombuffer(image_jpeg, dtype=np.uint8), cv2.IMREAD_COLOR)
    if bgr is None:
        return []
    return ocr_scanned_page_lines(bgr)


def _process_page_jpeg(image_jpeg: bytes, limits: PreprocessLimits) -> dict:
    import cv2
    import numpy as np
    from PIL import Image, UnidentifiedImageError
    import io

    from docreader.parser.image_preprocess import ocr_scanned_page_lines

    try:
        try:
            with Image.open(io.BytesIO(image_jpeg)) as header:
                width, height = header.size
                if width * height > limits.max_pixels:
                    return {"status": "image_too_large", "lines": []}
        except (UnidentifiedImageError, OSError, Image.DecompressionBombError):
            return {"status": "undecodable", "lines": []}

        bgr = cv2.imdecode(np.frombuffer(image_jpeg, dtype=np.uint8), cv2.IMREAD_COLOR)
        if bgr is None:
            return {"status": "undecodable", "lines": []}
        height, width = bgr.shape[:2]
        if width * height > limits.max_pixels:
            return {"status": "image_too_large", "lines": []}
        lines = ocr_scanned_page_lines(bgr)
        return {"status": "ok", "lines": lines}
    except MemoryError:
        return {"status": "memory_limit", "lines": []}
    except Exception:
        logger.exception("scanned_ocr_worker failed")
        return {"status": "failed", "lines": []}


def main() -> None:
    from docreader.preprocess_worker import apply_process_limits

    limits = PreprocessLimits(**json.loads(sys.argv[2]))
    connection = _Channel(socket.socket(fileno=int(sys.argv[1])))
    try:
        apply_process_limits(limits, int(sys.argv[3]))
        import cv2

        cv2.setNumThreads(limits.threads)
        logging.basicConfig(level=logging.INFO)
        logger.info("scanned_ocr_worker initialized with ONNX provider=%s", resolve_preferred_onnx_provider())
        connection.send_bytes(b"ready")
        while connection.poll(WORKER_IDLE_SECONDS):
            image_jpeg = connection.recv_bytes()
            result = _process_page_jpeg(image_jpeg, limits)
            connection.send_bytes(json.dumps(result, ensure_ascii=False).encode("utf-8"))
            if result["status"] in ("memory_limit", "failed"):
                break
    except (EOFError, BrokenPipeError):
        pass
    finally:
        connection.close()


if __name__ == "__main__":
    main()
