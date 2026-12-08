"""Regression tests for PY-4: per-segment path parameter encoding and traversal blocking."""

import os
import sys
import unittest
from unittest.mock import patch

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from weknora_mcp_server import WeKnoraClient  # noqa: E402


class TestWeKnoraClientPathParamSecurity(unittest.TestCase):
    def setUp(self) -> None:
        self.client = WeKnoraClient("http://localhost:8080/api/v1", "test-key")

    def test_encode_path_segment_rejects_traversal_controls_nfkc_and_deep_encoding(self) -> None:
        bad_values = [
            "",
            "   ",
            ".",
            "..",
            "../tenants",
            "kb1/../../admin",
            "kb1/extra-segment",
            "%2e%2e",
            "%2e%2e%2fadmin",
            "%252e%252e%252fadmin",
            "%25252e%25252e",
            ".%25252e",
            "%2525252525252525252e",  # excessive percent-encoding depth (>8)
            "kb1%2fextra",
            "kb1\\admin",
            "kb1?admin=1",
            "kb1#frag",
            "kb1\r\nX-Injected: 1",
            "kb1\x00null",
            "a\tb",
            "\tkb1",
            "kb1\x1b",
            "kb1\x7f",
            "kb1\u0085",
            "kb1%09tab",
            "\uff0e\uff0e",  # NFKC fullwidth ".."
            "\u2025",        # NFKC two-dot leader ".."
            "kb1\uff0fadmin",  # NFKC fullwidth "/"
            "kb1\uff3cadmin",  # NFKC fullwidth "\"
            "kb1\uff1fx=1",    # NFKC fullwidth "?"
            "kb1\uff03frag",   # NFKC fullwidth "#"
            None,
            True,
        ]
        for val in bad_values:
            with self.subTest(val=val):
                with self.assertRaises(ValueError):
                    WeKnoraClient._encode_path_segment(val, "kb_id")

    def test_validate_endpoint_path_rejects_triple_encoding_controls_and_nfkc(self) -> None:
        bad_endpoints = [
            "",
            "knowledge-bases/kb1",
            "/kb/../admin",
            "/kb/%25252e%25252e/admin",
            "/kb/a\tb",
            "/kb/a\x1bc",
            "/kb/a\x7f",
            "/kb/a\u0085",
            "/kb/%09a",
            "/kb/\uff0e\uff0e/admin",
            "/kb/x\uff1fy=1",
            "/kb/x\uff03frag",
            "/kb/x\\y",
        ]
        for ep in bad_endpoints:
            with self.subTest(ep=ep):
                with self.assertRaises(ValueError):
                    WeKnoraClient._validate_endpoint_path(ep)

    def test_encode_path_segment_allows_valid_ids_and_encodes_spaces(self) -> None:
        self.assertEqual(
            WeKnoraClient._encode_path_segment("550e8400-e29b-41d4-a716-446655440000", "kb_id"),
            "550e8400-e29b-41d4-a716-446655440000",
        )
        self.assertEqual(WeKnoraClient._encode_path_segment(42, "tenant_id"), "42")
        self.assertEqual(WeKnoraClient._encode_path_segment("my page", "slug"), "my%20page")

    def test_direct_http_and_sse_paths_reject_traversal(self) -> None:
        for payload in ("../admin", "%25252e%25252e", "sess1/extra", "sess1?x=1", "\uff0e\uff0e"):
            with self.subTest(method="chat", payload=payload):
                with self.assertRaises(ValueError):
                    self.client.chat(payload, "hello")
            with self.subTest(method="agent_chat", payload=payload):
                with self.assertRaises(ValueError):
                    self.client.agent_chat(payload, "hello", "agent-1")
            with self.subTest(method="create_knowledge_from_file", payload=payload):
                with self.assertRaises(ValueError):
                    self.client.create_knowledge_from_file(payload, "/tmp/nonexistent.txt")

    def test_wiki_hierarchical_slug_allowed_while_traversal_rejected(self) -> None:
        with patch.object(self.client, "_request", return_value={"ok": True}) as mock_req:
            self.client.wiki_read_page("kb-1", "entity/acme corp")
            mock_req.assert_called_once_with("GET", "/knowledgebase/kb-1/wiki/pages/entity/acme%20corp")

        for bad_slug in ("/leading", "trailing/", "a//b", "entity/../secret", "entity/%25252e%25252e/secret", "entity/\uff0e\uff0e"):
            with self.subTest(bad_slug=bad_slug):
                with self.assertRaises(ValueError):
                    self.client.wiki_read_page("kb-1", bad_slug)

    def test_rest_methods_encode_path_segments_before_request(self) -> None:
        with patch.object(self.client, "_request", return_value={"ok": True}) as mock_req:
            self.client.wiki_read_page("kb-1", "release notes")
            mock_req.assert_called_once_with("GET", "/knowledgebase/kb-1/wiki/pages/release%20notes")

        with patch.object(self.client, "_request", return_value={"ok": True}):
            with self.assertRaises(ValueError):
                self.client.get_knowledge_base("kb-1/../../tenants")
            with self.assertRaises(ValueError):
                self.client.delete_chunk("kw-1", "ch-1/../../admin")
            with self.assertRaises(ValueError):
                self.client.wiki_read_page("kb-1", "../secret")


if __name__ == "__main__":
    unittest.main()
