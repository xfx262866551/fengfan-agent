"""Task 233 (PROD-P1-19) unit tests for DocReader tempfile hygiene & ImageMagick sandboxing."""

from __future__ import annotations

import ast
import logging
import os
import subprocess
import tempfile
import unittest
from concurrent.futures import Future
from pathlib import Path
from unittest.mock import patch

from PIL import Image

from docreader.parser import docx_parser, pptx_media
from docreader.utils.sandbox_executor import DEFAULT_BLOCKING_PROXY, SandboxExecutor


class TestDocxTempfileHygiene(unittest.TestCase):
    def test_process_document_cleans_up_temp_file_and_worker_img_dir_on_executor_exception(
        self,
    ) -> None:
        processor = docx_parser.Docx(
            max_image_size=1920,
            enable_multimodal=True,
            upload_file=lambda _p: "",
        )
        processor.doc = object()
        processor.para_page_mapping = {0: [0]}

        recorded: dict[str, str] = {}

        def failing_execute(args_list, _max_workers):
            temp_file_path = args_list[0][6]
            temp_img_root = args_list[0][8]
            self.assertTrue(os.path.isfile(temp_file_path))
            self.assertIsNotNone(temp_img_root)
            self.assertTrue(os.path.isdir(temp_img_root))

            # Simulate a worker that wrote an extracted image before crashing.
            img = Image.new("RGB", (64, 64), (200, 40, 40))
            orphan_path = docx_parser._save_image_to_temp(
                logging.getLogger(__name__),
                img,
                page_num=0,
                img_idx=0,
                temp_img_root=temp_img_root,
            )
            self.assertIsNotNone(orphan_path)
            self.assertTrue(os.path.isfile(orphan_path))

            recorded["temp_file_path"] = temp_file_path
            recorded["temp_img_root"] = temp_img_root
            recorded["orphan_path"] = orphan_path
            recorded["orphan_dir"] = os.path.dirname(orphan_path)
            raise RuntimeError("simulated worker pool failure")

        with patch.object(
            processor, "_execute_multiprocess_tasks", side_effect=failing_execute
        ):
            with self.assertRaisesRegex(RuntimeError, "simulated worker pool failure"):
                processor._process_document(
                    binary=b"PK\x03\x04fake-docx",
                    pages_to_process=[0],
                    from_page=0,
                    to_page=10,
                    max_workers=1,
                )

        self.assertFalse(os.path.exists(recorded["temp_file_path"]))
        self.assertFalse(os.path.exists(recorded["orphan_path"]))
        self.assertFalse(os.path.exists(recorded["orphan_dir"]))
        self.assertFalse(os.path.exists(recorded["temp_img_root"]))

    def test_collect_process_results_cleans_up_temp_img_dirs_when_processing_raises(
        self,
    ) -> None:
        processor = docx_parser.Docx(
            max_image_size=1920,
            enable_multimodal=True,
            upload_file=lambda _p: "",
        )
        img = Image.new("RGB", (64, 64), (30, 90, 200))
        img_path = docx_parser._save_image_to_temp(
            logging.getLogger(__name__), img, page_num=0, img_idx=0
        )
        self.assertIsNotNone(img_path)
        img_dir = os.path.dirname(img_path)
        self.assertTrue(os.path.isfile(img_path))
        self.assertTrue(os.path.isdir(img_dir))

        img_data = docx_parser.ImageData()
        img_data.local_path = img_path
        line = docx_parser.LineData(text="body", images=[img_data], page_num=0)

        fut: Future = Future()
        fut.set_result([line])

        with patch.object(
            processor,
            "_process_multiprocess_results",
            side_effect=RuntimeError("simulated image OCR/upload failure"),
        ):
            with self.assertRaisesRegex(
                RuntimeError, "simulated image OCR/upload failure"
            ):
                processor._collect_process_results({fut: 0}, [(0,)], 0.0)

        self.assertFalse(os.path.exists(img_path))
        self.assertFalse(os.path.exists(img_dir))

    def test_save_image_to_temp_cleans_up_dir_on_save_failure(self) -> None:
        created_dirs: list[str] = []
        real_mkdtemp = tempfile.mkdtemp

        def tracking_mkdtemp(*args, **kwargs):
            path = real_mkdtemp(*args, **kwargs)
            created_dirs.append(path)
            return path

        class FailingImage:
            def save(self, _path, format="PNG"):
                raise OSError(28, "No space left on device")

        with patch.object(docx_parser.tempfile, "mkdtemp", side_effect=tracking_mkdtemp):
            result = docx_parser._save_image_to_temp(
                logging.getLogger(__name__), FailingImage(), page_num=1, img_idx=2
            )

        self.assertIsNone(result)
        self.assertEqual(len(created_dirs), 1)
        self.assertFalse(os.path.exists(created_dirs[0]))

    def test_prepare_document_sharing_cleans_up_on_write_failure(self) -> None:
        processor = docx_parser.Docx(
            max_image_size=1920,
            enable_multimodal=False,
            upload_file=lambda _p: "",
        )
        created_files: list[str] = []
        real_ntf = tempfile.NamedTemporaryFile

        def failing_ntf(*args, **kwargs):
            handle = real_ntf(*args, **kwargs)
            created_files.append(handle.name)

            class Wrapper:
                def __init__(self):
                    self.name = handle.name

                def write(self, _data):
                    raise OSError(28, "No space left on device")

                def close(self):
                    handle.close()

            return Wrapper()

        with patch.object(
            docx_parser.tempfile, "NamedTemporaryFile", side_effect=failing_ntf
        ):
            with self.assertRaises(OSError):
                processor._prepare_document_sharing(b"docx-bytes")

        self.assertEqual(len(created_files), 1)
        self.assertFalse(os.path.exists(created_files[0]))


class TestPptxMediaImageMagickSandboxing(unittest.TestCase):
    def test_rasterize_with_imagemagick_delegates_to_sandbox_executor(self) -> None:
        calls: list[tuple[str, int, list[str]]] = []
        expected_png = b"\x89PNG\r\n\x1a\nfake-sandboxed-png"

        def fake_execute(executor_self: SandboxExecutor, cmd: list[str]):
            calls.append((executor_self.proxy, executor_self.default_timeout, list(cmd)))
            dst_path = cmd[2]
            with open(dst_path, "wb") as fh:
                fh.write(expected_png)
            return b"", b"", 0

        with (
            patch.object(pptx_media, "_find_convert", return_value="/usr/bin/convert"),
            patch.object(SandboxExecutor, "execute_in_sandbox", fake_execute),
            patch.object(
                subprocess,
                "run",
                side_effect=AssertionError("bare subprocess.run must not be called"),
            ),
        ):
            result = pptx_media._rasterize_with_imagemagick(b"wmf-payload", ".wmf")

        self.assertEqual(result, expected_png)
        self.assertEqual(len(calls), 1)
        proxy, timeout, cmd = calls[0]
        self.assertEqual(proxy, DEFAULT_BLOCKING_PROXY)
        self.assertEqual(timeout, 60)
        self.assertEqual(cmd[0], "/usr/bin/convert")
        self.assertTrue(cmd[1].endswith("input.wmf"))
        self.assertTrue(cmd[2].endswith("output.png"))

    def test_rasterize_with_imagemagick_handles_sandbox_timeout_and_nonzero_exit(
        self,
    ) -> None:
        with (
            patch.object(pptx_media, "_find_convert", return_value="/usr/bin/convert"),
            patch.object(
                SandboxExecutor,
                "execute_in_sandbox",
                side_effect=RuntimeError("All sandbox methods failed"),
            ),
        ):
            self.assertIsNone(pptx_media._rasterize_with_imagemagick(b"wmf", ".wmf"))

        with (
            patch.object(pptx_media, "_find_convert", return_value="/usr/bin/convert"),
            patch.object(
                SandboxExecutor,
                "execute_in_sandbox",
                return_value=(b"", b"convert error", 1),
            ),
        ):
            self.assertIsNone(pptx_media._rasterize_with_imagemagick(b"wmf", ".wmf"))

    def test_pptx_media_has_no_bare_subprocess_run(self) -> None:
        src_path = Path(pptx_media.__file__).resolve()
        tree = ast.parse(src_path.read_text(encoding="utf-8"))
        for node in ast.walk(tree):
            if isinstance(node, ast.Import):
                for alias in node.names:
                    self.assertNotEqual(
                        alias.name,
                        "subprocess",
                        "pptx_media.py must delegate command execution to SandboxExecutor",
                    )
            elif isinstance(node, ast.ImportFrom):
                self.assertNotEqual(
                    node.module,
                    "subprocess",
                    "pptx_media.py must delegate command execution to SandboxExecutor",
                )


if __name__ == "__main__":
    unittest.main()
