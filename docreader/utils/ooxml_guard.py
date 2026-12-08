"""OOXML (.docx / .xlsx / .pptx) ZIP-bomb & archive safety guard (Task 215 / A121)."""

from __future__ import annotations

import io
import re
import zipfile
import zlib

from docreader.config import CONFIG

DEFAULT_MAX_OOXML_ENTRIES = 10_000
DEFAULT_MAX_OOXML_RATIO = 200
RATIO_MIN_UNCOMPRESSED_BYTES = 16 * 1024 * 1024  # Only enforce ratio above 16 MiB to avoid tiny XML false positives
DEFAULT_MAX_XLSX_MERGE_RANGE_CELLS = 50_000
DEFAULT_MAX_XLSX_MERGE_TOTAL_CELLS = 200_000
_STREAM_READ_CHUNK = 65536
_TAIL_OVERLAP_BYTES = 256
_XLSX_MERGE_REF_RE = re.compile(
    rb'mergeCell\b[^>]*\bref\s*=\s*["\']([A-Za-z]{1,3})(\d{1,8})(?::([A-Za-z]{1,3})(\d{1,8}))?["\']'
)


def _col_letters_to_index(col: bytes) -> int:
    idx = 0
    for b in col.upper():
        idx = idx * 26 + (b - 64)
    return idx


class OOXMLArchiveSafetyError(ValueError):
    """Raised when an OOXML archive exceeds entry-count, byte-budget, or bomb-ratio limits."""


def validate_ooxml_zip_safety(
    content: bytes,
    *,
    max_uncompressed_bytes: int | None = None,
    max_entries: int = DEFAULT_MAX_OOXML_ENTRIES,
    max_ratio: int = DEFAULT_MAX_OOXML_RATIO,
) -> None:
    """Validate ZIP central directory AND stream-verify actual decompressed byte budgets without RAM retention."""
    if not content:
        return

    bio = io.BytesIO(content)
    if not zipfile.is_zipfile(bio):
        return
    bio.seek(0)

    budget = (
        max_uncompressed_bytes
        if max_uncompressed_bytes is not None and max_uncompressed_bytes > 0
        else CONFIG.max_ooxml_uncompressed_bytes
    )

    try:
        zf = zipfile.ZipFile(bio)
    except zipfile.BadZipFile:
        return

    with zf:
        infos = zf.infolist()
        if len(infos) > max_entries:
            raise OOXMLArchiveSafetyError(
                f"OOXML archive contains {len(infos)} entries, exceeding limit {max_entries}"
            )
        declared_total = 0
        for info in infos:
            file_size = max(0, int(info.file_size or 0))
            comp_size = max(1, int(info.compress_size or 0))
            declared_total += file_size
            if declared_total > budget:
                raise OOXMLArchiveSafetyError(
                    f"OOXML archive uncompressed size exceeds {budget} bytes limit"
                )
            if file_size >= RATIO_MIN_UNCOMPRESSED_BYTES and (file_size / comp_size) > max_ratio:
                raise OOXMLArchiveSafetyError(
                    f"OOXML entry {info.filename!r} exceeds compression ratio limit ({max_ratio}:1)"
                )

        # Stream-verify actual inflated bytes in 64 KiB chunks (zero heap accumulation) so spoofed
        # Central Directory `file_size` headers or data-descriptor bombs cannot bypass the budget.
        actual_total = 0
        xlsx_merge_total = 0
        for info in infos:
            if info.is_dir():
                continue
            comp_size = max(1, int(info.compress_size or 0))
            entry_actual = 0
            lower_name = info.filename.lower()
            check_xlsx_merge = lower_name.startswith("xl/worksheets/") and lower_name.endswith(".xml")
            tail = b""
            try:
                with zf.open(info, "r") as fp:
                    while True:
                        chunk = fp.read(_STREAM_READ_CHUNK)
                        if not chunk:
                            break
                        n = len(chunk)
                        entry_actual += n
                        actual_total += n
                        if actual_total > budget:
                            raise OOXMLArchiveSafetyError(
                                f"OOXML archive actual inflated stream exceeds {budget} bytes limit"
                            )
                        if entry_actual >= RATIO_MIN_UNCOMPRESSED_BYTES and (entry_actual / comp_size) > max_ratio:
                            raise OOXMLArchiveSafetyError(
                                f"OOXML entry {info.filename!r} actual stream exceeds compression ratio limit ({max_ratio}:1)"
                            )
                        if check_xlsx_merge:
                            window = tail + chunk
                            last_end = 0
                            for m in _XLSX_MERGE_REF_RE.finditer(window):
                                last_end = m.end()
                                c1 = _col_letters_to_index(m.group(1))
                                r1 = int(m.group(2))
                                c2 = _col_letters_to_index(m.group(3)) if m.group(3) else c1
                                r2 = int(m.group(4)) if m.group(4) else r1
                                cells = (abs(r2 - r1) + 1) * (abs(c2 - c1) + 1)
                                if cells > DEFAULT_MAX_XLSX_MERGE_RANGE_CELLS:
                                    raise OOXMLArchiveSafetyError(
                                        f"OOXML worksheet {info.filename!r} mergeCell range spans {cells} cells, "
                                        f"exceeding limit {DEFAULT_MAX_XLSX_MERGE_RANGE_CELLS}"
                                    )
                                xlsx_merge_total += cells
                                if xlsx_merge_total > DEFAULT_MAX_XLSX_MERGE_TOTAL_CELLS:
                                    raise OOXMLArchiveSafetyError(
                                        f"OOXML workbook total mergeCell coverage ({xlsx_merge_total} cells) "
                                        f"exceeds limit {DEFAULT_MAX_XLSX_MERGE_TOTAL_CELLS}"
                                    )
                            tail = window[max(last_end, len(window) - _TAIL_OVERLAP_BYTES):]
            except OOXMLArchiveSafetyError:
                raise
            except (zipfile.BadZipFile, zlib.error, RuntimeError, NotImplementedError, EOFError, OverflowError) as exc:
                raise OOXMLArchiveSafetyError(
                    f"Malformed, encrypted, or unsupported OOXML entry {info.filename!r}: {exc}"
                ) from exc
            except Exception as exc:
                raise OOXMLArchiveSafetyError(
                    f"Unexpected error validating OOXML entry {info.filename!r}: {exc}"
                ) from exc
