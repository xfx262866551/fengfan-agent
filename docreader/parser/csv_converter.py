"""Keep CSV field boundaries intact in MarkItDown's Markdown tables."""

import csv
import io

from charset_normalizer import from_bytes
from markitdown import DocumentConverterResult
from markitdown.converters import CsvConverter


def _escape_cell(value: str) -> str:
    return (
        value.replace("\\", "\\\\")
        .replace("|", "\\|")
        .replace("\r\n", "<br />")
        .replace("\n", "<br />")
        .replace("\r", "<br />")
    )


class EscapedCSVConverter(CsvConverter):
    def convert(self, file_stream, stream_info, **kwargs):
        # Keep MarkItDown's charset selection and header-width policy while handling
        # leading blank lines and unrecognized byte encodings safely (任务203/R3-#19).
        data = file_stream.read()
        if not data:
            return DocumentConverterResult(markdown="")
        if stream_info.charset:
            content = data.decode(stream_info.charset, errors="replace")
        else:
            best = from_bytes(data).best()
            content = str(best) if best is not None else data.decode("utf-8", errors="replace")
        all_rows = list(csv.reader(io.StringIO(content)))
        rows = [r for r in all_rows if any(c.strip() for c in r)]
        if not rows:
            return DocumentConverterResult(markdown="")
        width = max((len(r) for r in rows), default=0)
        if width == 0:
            return DocumentConverterResult(markdown="")
        header = rows[0][:width] + [""] * max(0, width - len(rows[0]))
        output = [
            "| " + " | ".join(_escape_cell(c) for c in header) + " |",
            "| " + " | ".join(["---"] * width) + " |",
        ]
        for row in rows[1:]:
            cells = row[:width] + [""] * max(0, width - len(row))
            output.append("| " + " | ".join(_escape_cell(c) for c in cells) + " |")
        return DocumentConverterResult(markdown="\n".join(output))
