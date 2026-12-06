"""Process-group & network-blocking sandbox executor for external document converters."""

from __future__ import annotations

import logging
import os
import signal
import subprocess
import time
from typing import List, Optional

from docreader.config import CONFIG

logger = logging.getLogger(__name__)

DEFAULT_BLOCKING_PROXY = "http://128.0.0.1:1"


class SandboxExecutor:
    """Sandbox executor for running converter commands with proxy isolation and pgid cleanup."""

    def __init__(self, proxy: Optional[str] = None, default_timeout: int = 60):
        # Use explicit proxy, configured external proxy, or default dead-end proxy.
        self.proxy = proxy or CONFIG.external_https_proxy or DEFAULT_BLOCKING_PROXY
        self.default_timeout = default_timeout

    def execute_in_sandbox(self, cmd: List[str]) -> tuple[bytes, bytes, int]:
        sandbox_methods = [
            self._execute_with_proxy,
        ]
        for method in sandbox_methods:
            try:
                return method(cmd)
            except Exception as e:
                logger.warning("Sandbox method %s failed: %s", method.__name__, e)
                continue
        raise RuntimeError("All sandbox methods failed")

    def _execute_with_proxy(self, cmd: List[str]) -> tuple[bytes, bytes, int]:
        env = os.environ.copy()
        if self.proxy:
            env["http_proxy"] = self.proxy
            env["https_proxy"] = self.proxy
            env["HTTP_PROXY"] = self.proxy
            env["HTTPS_PROXY"] = self.proxy
            if self.proxy == DEFAULT_BLOCKING_PROXY:
                # Prevent inherited container NO_PROXY (e.g. postgres,redis,minio,127.0.0.1)
                # from bypassing the dead-end proxy during LibreOffice OLE/WEBSERVICE resolution.
                env["no_proxy"] = ""
                env["NO_PROXY"] = ""

        logger.info("Executing command with proxy: %s", " ".join(cmd))
        if self.proxy:
            logger.info("Using proxy: %s", self.proxy)

        is_posix = os.name == "posix"
        process = subprocess.Popen(
            cmd,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            env=env,
            start_new_session=is_posix,
        )
        process_group_id = process.pid if is_posix else None

        try:
            stdout, stderr = process.communicate(timeout=self.default_timeout)
            return stdout, stderr, process.returncode
        except subprocess.TimeoutExpired:
            try:
                self._kill_timed_out_command(process, process_group_id)
            finally:
                self._reap_timed_out_process(process)
            raise RuntimeError(
                f"Command execution timeout after {self.default_timeout} seconds"
            )

    def _kill_timed_out_command(
        self, process: subprocess.Popen, process_group_id: Optional[int]
    ) -> None:
        if process_group_id is None:
            try:
                process.kill()
            except OSError:
                pass
            return

        self._signal_process_group(process_group_id, signal.SIGTERM)
        grace_period = 0.5
        grace_deadline = time.monotonic() + grace_period
        try:
            process.wait(timeout=grace_period)
        except subprocess.TimeoutExpired:
            pass
        remaining_grace_period = grace_deadline - time.monotonic()
        if remaining_grace_period > 0:
            time.sleep(remaining_grace_period)
        self._signal_process_group(process_group_id, signal.SIGKILL)

    @staticmethod
    def _signal_process_group(process_group_id: int, sig: int) -> None:
        try:
            os.killpg(process_group_id, sig)
        except OSError:
            pass

    @staticmethod
    def _reap_timed_out_process(
        process: subprocess.Popen, timeout: float = 1.0
    ) -> None:
        try:
            process.wait(timeout=timeout)
        except subprocess.TimeoutExpired:
            try:
                process.kill()
            except OSError:
                pass
            try:
                process.wait(timeout=timeout)
            except subprocess.TimeoutExpired:
                logger.warning(
                    "Timed-out command pid=%s did not exit after SIGKILL",
                    process.pid,
                )
        finally:
            for pipe in (process.stdout, process.stderr):
                if pipe is not None:
                    try:
                        pipe.close()
                    except OSError:
                        pass
