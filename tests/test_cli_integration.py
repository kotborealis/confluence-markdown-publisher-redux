"""Process-boundary mocked integration tests; these do not contact Confluence or Kerberos."""

from __future__ import annotations

import base64
import json
import os
import shutil
import subprocess
import tempfile
import unittest
import xml.etree.ElementTree as ET
from pathlib import Path
from typing import TypedDict, cast

FIXTURES = Path(__file__).parent / "fixtures" / "integration"
API = "https://confluence.integration.test/rest/api"
PAGE_URL = "https://confluence.integration.test/spaces/SYN/pages/456"
COMMENT_BODY = (
    '<p><ac:inline-comment-marker ac:ref="comment-ref">Anchor phrase for retained review '
    "comments.</ac:inline-comment-marker></p>"
)


class CallRecord(TypedDict, total=False):
    argv: list[str]
    stdin: str
    tool: str
    upload_name: str
    upload_bytes_b64: str


FAKE_CURL = r"""#!/usr/bin/env python3
import base64, json, os, pathlib, sys
from urllib.parse import urlsplit

args = sys.argv[1:]
state_path = pathlib.Path(os.environ["FAKE_STATE"])
log_path = pathlib.Path(os.environ["FAKE_LOG"])
state = json.loads(state_path.read_text())
stdin = sys.stdin.read()
record = {"argv": args, "stdin": stdin}
upload = next((arg for arg in args if arg.startswith("file=@")), None)
if upload:
    source = upload.split("file=@", 1)[1].split(";filename=", 1)[0]
    record["upload_name"] = upload.split(";filename=", 1)[1]
    record["upload_bytes_b64"] = base64.b64encode(pathlib.Path(source).read_bytes()).decode()
log_path.open("a").write(json.dumps(record) + "\n")

def fail(message):
    print("unexpected fake curl request: " + message, file=sys.stderr)
    raise SystemExit(91)

url = next((arg for arg in reversed(args) if arg.startswith("http")), "")
if not url:
    fail("missing request URL")
path = urlsplit(url).path
method = "GET"
if "-X" in args:
    method = args[args.index("-X") + 1]

def respond(body="", status=200):
    if body:
        sys.stdout.write(body)
    sys.stdout.write("\n")
    sys.stdout.write(str(status))

if path.endswith("/content/123"):
    respond()
    raise SystemExit(0)

if upload:
    if method != "GET" or not path.endswith("/content/456/child/attachment"):
        fail("multipart " + url)
    respond('{"results":[]}')
elif method == "POST":
    if (
        path != "/rest/api/content"
        or "--data-binary" not in args
        or args[args.index("--data-binary") + 1] != "@-"
    ):
        fail("POST " + url)
    if state.get("failure") == "post400":
        respond(
            '{"statusCode":400,"message":"synthetic rejection","reason":"Bad Request"}',
            400,
        )
    else:
        respond('{"id":"456"}')
elif method == "PUT":
    if path != "/rest/api/content/456":
        fail("PUT " + url)
    respond('{"version":{"number":8}}')
elif method == "GET" and path == "/rest/api/content/456":
    if "expand=version" in url:
        respond('{"title":"Integration Sample","version":{"number":7}}')
    elif "expand=body.storage" in url:
        respond(json.dumps({"body":{"storage":{"value":state["old_body"]}}}))
    else:
        fail("page GET " + url)
else:
    fail(method + " " + url)
"""

FAKE_KLIST = r"""#!/usr/bin/env python3
import json, os, pathlib, sys
pathlib.Path(os.environ["FAKE_LOG"]).open("a").write(
    json.dumps({"tool":"klist","argv":sys.argv[1:]}) + "\n"
)
raise SystemExit(int(os.environ.get("KLIST_STATUS", "0")))
"""


class CliIntegrationTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.build_temp = tempfile.TemporaryDirectory()
        cls.cli = Path(cls.build_temp.name) / "opc"
        build_env = os.environ.copy()
        build_env["GO111MODULE"] = "on"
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
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.log = self.root / "calls.jsonl"
        self.state = self.root / "state.json"
        self.note_dir = self.root / "note"
        shutil.copytree(FIXTURES, self.note_dir)
        self.note = self.note_dir / "full-feature.md"
        self.write_state({})
        for name, content in (("curl", FAKE_CURL), ("klist", FAKE_KLIST)):
            path = self.bin / name
            path.write_text(content, encoding="utf-8")
            path.chmod(0o755)
        self.env = os.environ.copy()
        self.env.pop("PYTHONPATH", None)
        self.env.update(
            {
                "PATH": f"{self.bin}{os.pathsep}{os.environ.get('PATH', '')}",
                "OBSIDIAN_PUBLISH_CONFLUENCE_BASE_URL": "https://confluence.integration.test",
                "OBSIDIAN_PUBLISH_CONFLUENCE_SPACE": "SYN",
                "OBSIDIAN_PUBLISH_CONFLUENCE_PARENT_ID": "123",
                "FAKE_STATE": str(self.state),
                "FAKE_LOG": str(self.log),
            }
        )

    def tearDown(self) -> None:
        self.temp.cleanup()

    def write_state(self, state: dict[str, object]) -> None:
        self.state.write_text(json.dumps(state), encoding="utf-8")

    def calls(self) -> list[CallRecord]:
        if not self.log.exists():
            return []
        return [cast(CallRecord, json.loads(line)) for line in self.log.read_text().splitlines()]

    def run_cli(
        self, *args: str, env: dict[str, str] | None = None
    ) -> subprocess.CompletedProcess[str]:
        return subprocess.run(
            [str(self.cli), str(self.note), *args],
            cwd=Path(__file__).parents[1],
            env=env or self.env,
            text=True,
            capture_output=True,
            check=False,
        )

    def test_create_and_update_exercise_cli_publish_flow(self) -> None:
        created = self.run_cli()
        self.assertEqual(created.returncode, 0, created.stderr)
        entries = self.calls()
        self.assertTrue(any(call.get("tool") == "klist" for call in entries))
        post = next(
            call
            for call in entries
            if "-X" in call["argv"] and call["argv"][call["argv"].index("-X") + 1] == "POST"
        )
        self.assertEqual(post["argv"][post["argv"].index("--data-binary") + 1], "@-")
        payload = json.loads(post["stdin"])
        post_url = next(arg for arg in post["argv"] if arg.startswith(API))
        self.assertIn("notifyWatchers=false", post_url)
        body = payload["body"]["storage"]["value"]
        for expected in (
            '<ac:structured-macro ac:name="toc" ac:schema-version="1" />',
            'ac:name="plantuml"',
            "<ac:task>",
            'ac:width="640"',
            "ri:attachment",
            "Project Notes",
            '<ac:parameter ac:name="language">python</ac:parameter>',
            "print(&quot;ordinary code remains code&quot;)",
        ):
            self.assertIn(expected, body)
        self.assertEqual(len([call for call in entries if call.get("upload_name")]), 3)
        uploads = {
            call["upload_name"]: base64.b64decode(call["upload_bytes_b64"])
            for call in entries
            if call.get("upload_name")
        }
        self.assertTrue(all(name.startswith("opc-") for name in uploads))
        self.assertTrue(
            any(b"synthetic integration image bytes" in data for data in uploads.values())
        )
        self.assertTrue(any(name.endswith("-board.canvas") for name in uploads))
        self.assertTrue(any(name.endswith("-board.svg") for name in uploads))
        svg = next(data.decode("utf-8") for name, data in uploads.items() if name.endswith(".svg"))
        svg_root = ET.fromstring(svg)
        visible_svg_text = "".join(svg_root.itertext())
        for expected in (
            "Canvas start",
            "Canvas Markdown",
            "A quoted Canvas insight",
            "Bold label",
            "italic label",
            "inline_code",
            "Project link",
            "Parent item",
            "Nested child",
            "canvas code",
        ):
            self.assertIn(expected, visible_svg_text)
        self.assertIn("<text", svg)
        self.assertIn("<tspan", svg)
        self.assertRegex(svg, r"(?:href|xlink:href)=\"https://example\.test/docs\"")
        self.assertRegex(svg, r"(?:code|font-family|font-style|font-weight)")

        def text_position(fragment: str) -> tuple[str | None, ...]:
            matches = [
                element
                for element in svg_root.iter()
                if fragment in "".join(element.itertext())
                and element.tag.rsplit("}", 1)[-1] in {"text", "tspan"}
            ]
            self.assertTrue(matches, f"SVG text missing {fragment!r}")
            element = matches[-1]
            return tuple(element.get(attr) for attr in ("x", "y", "dx", "dy"))

        self.assertNotEqual(
            text_position("Wrap"),
            text_position("narrow"),
            "ordinary text in the narrow node should wrap onto separate rows",
        )
        self.assertNotEqual(
            text_position("First hard-break row"),
            text_position("Second hard-break row"),
            "a single newline should render as a hard break",
        )
        self.assertIn("confluence_url:", self.note.read_text())

        self.write_state({"old_body": COMMENT_BODY})
        before_update = len(self.calls())
        updated = self.run_cli()
        self.assertEqual(updated.returncode, 0, updated.stderr)
        calls = self.calls()[before_update:]
        get_urls = [
            call["argv"][-1]
            for call in calls
            if call["argv"][-1].startswith(API) and "-X" not in call["argv"]
        ]
        self.assertTrue(any("expand=version" in url for url in get_urls))
        self.assertTrue(any("expand=body.storage" in url for url in get_urls))
        put = next(
            call
            for call in calls
            if "-X" in call["argv"] and call["argv"][call["argv"].index("-X") + 1] == "PUT"
        )
        update_payload = json.loads(put["stdin"])
        self.assertEqual(update_payload["id"], "456")
        self.assertEqual(update_payload["version"]["number"], 8)
        self.assertIn('ac:ref="comment-ref"', update_payload["body"]["storage"]["value"])
        self.assertIn(
            "Anchor phrase for retained review comments.",
            update_payload["body"]["storage"]["value"],
        )
        put_url = next(arg for arg in put["argv"] if arg.startswith(API))
        self.assertIn("notifyWatchers=false", put_url)
        self.assertEqual(len([call for call in calls if call.get("upload_name")]), 3)
        self.assertIn(PAGE_URL, self.note.read_text())

    def test_dry_run_needs_no_external_tools(self) -> None:
        env = self.env.copy()
        empty_path = self.root / "empty-path"
        empty_path.mkdir()
        env["PATH"] = str(empty_path)
        result = self.run_cli("--dry-run", env=env)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("Done: dry run", result.stdout)
        self.assertEqual(self.calls(), [])

    def test_api_400_fails_without_writing_page_url(self) -> None:
        self.write_state({"failure": "post400"})
        result = self.run_cli()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("HTTP 400", result.stderr)
        self.assertIn("synthetic rejection", result.stderr)
        self.assertNotIn("confluence_url:", self.note.read_text())


if __name__ == "__main__":
    unittest.main()
