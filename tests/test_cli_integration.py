"""Process-level CLI tests for the Go-native publisher."""

from __future__ import annotations

import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

FIXTURES = Path(__file__).parent / "fixtures" / "integration"


class CliIntegrationTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.build_temp = tempfile.TemporaryDirectory()
        cls.cli = Path(cls.build_temp.name) / "opc"
        build_env = os.environ.copy()
        build_env.update(
            {
                "GO111MODULE": "on",
                "GOPROXY": "http://127.0.0.1:3030",
            }
        )
        subprocess.run(
            ["go", "build", "-o", str(cls.cli), "./cmd/obsidian-publish-confluence"],
            cwd=Path(__file__).parents[1],
            env=build_env,
            text=True,
            capture_output=True,
            check=True,
        )

    @classmethod
    def tearDownClass(cls) -> None:
        cls.build_temp.cleanup()

    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)
        self.note_dir = self.root / "note"
        shutil.copytree(FIXTURES, self.note_dir)
        self.note = self.note_dir / "full-feature.md"
        self.original_note = self.note.read_bytes()
        self.empty_path = self.root / "empty-path"
        self.empty_path.mkdir()
        self.env = os.environ.copy()
        self.env.pop("PYTHONPATH", None)
        self.env.update(
            {
                "PATH": str(self.empty_path),
                "OBSIDIAN_PUBLISH_CONFLUENCE_BASE_URL": "http://127.0.0.1:1",
                "OBSIDIAN_PUBLISH_CONFLUENCE_SPACE": "SYN",
                "OBSIDIAN_PUBLISH_CONFLUENCE_PARENT_ID": "123",
            }
        )

    def tearDown(self) -> None:
        self.temp.cleanup()

    def run_cli(self, *args: str) -> subprocess.CompletedProcess[str]:
        return subprocess.run(
            [str(self.cli), str(self.note), *args],
            cwd=Path(__file__).parents[1],
            env=self.env,
            text=True,
            capture_output=True,
            check=False,
        )

    def test_dry_run_needs_no_auth_cache_or_network(self) -> None:
        self.env["KRB5CCNAME"] = "UNSUPPORTED:synthetic-cache"
        self.env["KRB5_CONFIG"] = str(self.root / "does-not-exist.conf")

        result = self.run_cli("--dry-run")

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("Done: dry run", result.stdout)
        self.assertEqual(self.note.read_bytes(), self.original_note)

    def test_invalid_auth_mode_is_rejected_and_cli_overrides_environment(self) -> None:
        self.env["OBSIDIAN_PUBLISH_CONFLUENCE_AUTH_MODE"] = "invalid"
        result = self.run_cli()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("Invalid auth mode", result.stderr)

        # A CLI selection takes precedence over the invalid environment value
        # and reaches authentication initialization instead of mode validation.
        self.env["KRB5CCNAME"] = "UNSUPPORTED:synthetic-cache"
        result = self.run_cli("--auth-mode", "auto")
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("Invalid auth mode", result.stderr)

    def test_missing_file_cache_fails_before_network_or_file_writes(self) -> None:
        config = self.root / "krb5.conf"
        config.write_text(
            "[libdefaults]\n default_realm = EXAMPLE.TEST\n",
            encoding="utf-8",
        )
        cache = self.root / "missing.ccache"
        self.env["KRB5CCNAME"] = f"FILE:{cache}"
        self.env["KRB5_CONFIG"] = str(config)
        self.env["OBSIDIAN_PUBLISH_CONFLUENCE_BASE_URL"] = "https://confluence.invalid"

        result = self.run_cli()

        self.assertNotEqual(result.returncode, 0)
        self.assertIn("load Kerberos credential cache", result.stderr)
        self.assertIn(str(cache), result.stderr)
        self.assertNotIn("HTTP", result.stderr)
        self.assertEqual(self.note.read_bytes(), self.original_note)


if __name__ == "__main__":
    unittest.main()
