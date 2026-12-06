"""Reclaim large request buffers after their gRPC worker has returned."""

import ctypes
import gc
import sys
import threading
from concurrent.futures import ThreadPoolExecutor

_LARGE_REQUEST_BYTES = 16 * 1024 * 1024
_PERIODIC_TRIM_INTERVAL = 12
_request_memory = threading.local()
_task_counter_lock = threading.Lock()
_task_counter = 0
_malloc_trim = (
    getattr(ctypes.CDLL(None), "malloc_trim", None)
    if sys.platform.startswith("linux")
    else None
)
if _malloc_trim is not None:
    _malloc_trim.argtypes = [ctypes.c_size_t]
    _malloc_trim.restype = ctypes.c_int


def track_request_size(size: int) -> None:
    if size >= _LARGE_REQUEST_BYTES:
        _request_memory.reclaim = True


class RequestThreadPoolExecutor(ThreadPoolExecutor):
    """Collect PDF wrapper cycles and trim idle arenas after large RPC tasks."""

    def submit(self, fn, /, *args, **kwargs):
        return super().submit(self._run, fn, args, kwargs)

    @staticmethod
    def _run(fn, args, kwargs):
        try:
            return fn(*args, **kwargs)
        finally:
            global _task_counter
            should_trim = getattr(_request_memory, "reclaim", False)
            if should_trim:
                _request_memory.reclaim = False
            else:
                with _task_counter_lock:
                    _task_counter += 1
                    if _task_counter >= _PERIODIC_TRIM_INTERVAL:
                        _task_counter = 0
                        should_trim = True
            if should_trim:
                # Reclaim cyclic wrappers and return fragmented sub-16MiB glibc arenas to OS.
                gc.collect()
                if _malloc_trim is not None:
                    _malloc_trim(0)
