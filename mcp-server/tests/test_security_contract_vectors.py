"""Cross-language MCP path-segment contract vector verification (P3-02 / Architecture #2)."""

from __future__ import annotations

import json
import sys
import unittest
from pathlib import Path

MCP_DIR = Path(__file__).resolve().parents[1]
if str(MCP_DIR) not in sys.path:
    sys.path.insert(0, str(MCP_DIR))

from weknora_mcp_server import WeKnoraClient  # noqa: E402


class TestSharedMCPPathContractVectors(unittest.TestCase):
    def test_mcp_path_segment_vectors(self):
        vec_path = Path(__file__).resolve().parents[2] / "testdata" / "contracts" / "security_contract_vectors.json"
        bundle = json.loads(vec_path.read_text(encoding="utf-8"))
        vectors = bundle.get("mcp_path_segments") or []
        self.assertGreater(len(vectors), 0)

        for tc in vectors:
            with self.subTest(vector=tc["id"]):
                seg = tc["segment"]
                if tc["expect_valid"]:
                    encoded = WeKnoraClient._encode_path_segment(seg, "param")
                    self.assertTrue(len(encoded) > 0)
                else:
                    with self.assertRaises(ValueError, msg=f"vector={tc['id']} segment={seg!r} should be rejected"):
                        WeKnoraClient._encode_path_segment(seg, "param")


if __name__ == "__main__":
    unittest.main()
