"""Local file path validation for MCP upload tools."""

from __future__ import annotations

import os
from typing import List, Optional

_active_transport: Optional[str] = None


def set_active_transport(transport: str) -> None:
    """Record the transport selected at server startup (CLI or run_* entry)."""
    global _active_transport
    _active_transport = transport.strip().lower()


def clear_active_transport() -> None:
    """Reset startup transport override (for tests)."""
    global _active_transport
    _active_transport = None


def _current_transport() -> str:
    if _active_transport is not None:
        return _active_transport
    return os.getenv("MCP_TRANSPORT", "stdio").strip().lower()


def _path_within_root(resolved_path: str, root: str) -> bool:
    root = os.path.realpath(root)
    resolved_path = os.path.realpath(resolved_path)
    try:
        common = os.path.commonpath([root, resolved_path])
    except ValueError:
        return False
    return common == root


_UPLOAD_DISABLED_MSG = (
    "local file upload is disabled: configure MCP_ALLOWED_UPLOAD_DIRS to enable create_knowledge_from_file"
)


def _allowed_upload_roots() -> List[str]:
    """Return directories local files may be read from for upload tools.

    Fail closed when MCP_ALLOWED_UPLOAD_DIRS is unset or empty instead of
    falling back to os.getcwd() (which would expose /app source and config inside containers).
    """
    raw = os.getenv("MCP_ALLOWED_UPLOAD_DIRS", "").strip()
    if not raw:
        raise ValueError(_UPLOAD_DISABLED_MSG)

    roots = [os.path.realpath(part.strip()) for part in raw.split(",") if part.strip()]
    if not roots:
        raise ValueError(_UPLOAD_DISABLED_MSG)
    return roots


def resolve_upload_file_path(file_path: str) -> str:
    """Resolve and validate a local file path for create_knowledge_from_file."""
    raw = (file_path or "").strip()
    if not raw:
        raise ValueError("file path is required")
    if "\x00" in raw:
        raise ValueError("file path contains invalid characters")

    roots = _allowed_upload_roots()
    resolved = os.path.realpath(raw)
    if not any(_path_within_root(resolved, root) for root in roots):
        raise ValueError("file path is outside allowed upload directories")
    if not os.path.isfile(resolved):
        raise ValueError(f"file not found: {file_path}")
    return resolved
