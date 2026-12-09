"""Cross-language Go <-> Python SSRF contract vector verification (P3-02 / Architecture #2)."""

from __future__ import annotations

import json
import os
import unittest
from pathlib import Path
from unittest.mock import patch

from docreader.utils import ssrf


def _load_vectors() -> dict:
    repo_candidate = Path(__file__).resolve().parents[2] / "testdata" / "contracts" / "security_contract_vectors.json"
    local_mirror = Path(__file__).resolve().parent / "testdata" / "security_contract_vectors.json"
    if repo_candidate.is_file() and local_mirror.is_file():
        if repo_candidate.read_bytes() != local_mirror.read_bytes():
            raise AssertionError(
                f"security contract vector mirror drift: {repo_candidate} != {local_mirror}"
            )
    path = repo_candidate if repo_candidate.is_file() else local_mirror
    return json.loads(path.read_text(encoding="utf-8"))


class TestSharedSecurityContractVectors(unittest.TestCase):
    def test_ssrf_vectors_match_go_contract(self):
        bundle = _load_vectors()
        vectors = bundle.get("ssrf_urls") or []
        self.assertGreater(len(vectors), 0)

        for tc in vectors:
            with self.subTest(vector=tc["id"]):
                env = {
                    "SSRF_WHITELIST": tc.get("whitelist", ""),
                    "SSRF_WHITELIST_EXTRA": "",
                    "SSRF_DNS_WHITELIST_ONLY": "",
                }
                with patch.dict(os.environ, env, clear=False):
                    ssrf.reset_ssrf_whitelist_cache_for_test()
                    try:
                        safe, reason = ssrf.is_ssrf_safe_url(tc["url"])
                        self.assertEqual(
                            tc["expect_safe"],
                            safe,
                            f"vector={tc['id']} url={tc['url']!r} whitelist={tc.get('whitelist')!r} reason={reason!r}",
                        )
                    finally:
                        ssrf.reset_ssrf_whitelist_cache_for_test()


if __name__ == "__main__":
    unittest.main()
