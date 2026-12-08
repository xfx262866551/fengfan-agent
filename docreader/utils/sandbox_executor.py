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

DEFAULT_BLOCKING_PROXY = "http://127.0.0.1:1"

_SAFE_ENV_KEYS = (
    "PATH",
    "HOME",
    "USER",
    "LOGNAME",
    "LANG",
    "LC_ALL",
    "LC_CTYPE",
    "TMPDIR",
    "TEMP",
    "TMP",
    "SYSTEMROOT",
    "WINDIR",
    "COMSPEC",
    "PATHEXT",
    "USERPROFILE",
    "LOCALAPPDATA",
    "APPDATA",
    "FONTCONFIG_PATH",
    "FONTCONFIG_FILE",
    "XDG_CONFIG_HOME",
    "XDG_CACHE_HOME",
    "SAL_USE_VCLPLUGIN",
)


class SandboxExecutor:
    """Sandbox executor for running converter commands with proxy isolation and pgid cleanup."""

    def __init__(
        self,
        proxy: Optional[str] = None,
        default_timeout: int = 60,
        extra_env: Optional[dict[str, str]] = None,
    ):
        # Always lock child converter processes (soffice/antiword) to the dead-end
        # blocking proxy — NEVER inherit CONFIG.external_https_proxy or caller egress proxies (P0-09).
        if proxy and proxy != DEFAULT_BLOCKING_PROXY:
            logger.warning(
                "SandboxExecutor ignoring non-blocking proxy %r; enforcing %s",
                proxy,
                DEFAULT_BLOCKING_PROXY,
            )
        self.proxy = DEFAULT_BLOCKING_PROXY
        self.default_timeout = default_timeout
        self.extra_env = dict(extra_env) if extra_env else {}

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
        # Build a minimal allowlisted environment so container secrets (e.g. GRPC_AUTH_TOKEN,
        # proxy credentials) are never exposed to external converter subprocesses.
        env = {k: os.environ[k] for k in _SAFE_ENV_KEYS if k in os.environ}
        if self.extra_env:
            env.update(self.extra_env)
        blocking_proxy = DEFAULT_BLOCKING_PROXY
        env["http_proxy"] = blocking_proxy
        env["https_proxy"] = blocking_proxy
        env["HTTP_PROXY"] = blocking_proxy
        env["HTTPS_PROXY"] = blocking_proxy
        env["all_proxy"] = blocking_proxy
        env["ALL_PROXY"] = blocking_proxy
        # Unconditionally clear NO_PROXY / no_proxy so inherited container hostnames
        # (postgres, redis, minio, 127.0.0.1, etc.) can never bypass network isolation.
        env["no_proxy"] = ""
        env["NO_PROXY"] = ""

        logger.info("Executing command with proxy: %s", " ".join(cmd))
        logger.info("Using proxy: %s", blocking_proxy)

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
