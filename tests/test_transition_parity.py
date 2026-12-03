from __future__ import annotations

import base64
import hashlib
import json
import os
import re
import shutil
import subprocess
import unittest
import xml.etree.ElementTree as ET
from pathlib import Path
from typing import TypedDict, cast

from obsidian_publish_confluence.convert import collect_attachments


class Attachment(TypedDict):
    name: str
    data: bytes


class ParityResult(TypedDict):
    body: str
    attachments: list[Attachment]


class GoAttachment(TypedDict):
    name: str
    data: str


class GoResult(TypedDict):
    body: str
    attachments: list[GoAttachment]


ROOT = Path(__file__).resolve().parents[1]
CURATED_NOTE = ROOT / "tests" / "fixtures" / "integration" / "full-feature.md"
TRANSITION_PARITY_NOTES = (
    ROOT / "tests" / "fixtures" / "transition-parity" / "nested-list.md",
    ROOT / "tests" / "fixtures" / "transition-parity" / "groups.md",
)
GO_HELPER = ROOT / "tests" / "transition_helper"


def _sha256(value: bytes) -> str:
    return hashlib.sha256(value).hexdigest()


_AC_NS = "http://atlassian.com/content"
_RI_NS = "http://atlassian.com/resource/identifier"


def _canonical_body(body: str) -> str:
    wrapped = f'<opc-root xmlns:ac="{_AC_NS}" xmlns:ri="{_RI_NS}">{body}</opc-root>'
    root = ET.fromstring(wrapped)
    for element in root.iter():
        if element.tag == f"{{{_AC_NS}}}task-uuid":
            element.text = "<TASK_UUID>"
        if f"{{{_AC_NS}}}macro-id" in element.attrib:
            element.set(f"{{{_AC_NS}}}macro-id", "<MACRO_ID>")

    def remove_element_only_whitespace(element: ET.Element) -> None:
        children = list(element)
        if children:
            has_text_content = bool(element.text and element.text.strip()) or any(
                child.tail and child.tail.strip() for child in children
            )
            if not has_text_content:
                element.text = None
                for child in children:
                    child.tail = None
        for child in children:
            remove_element_only_whitespace(child)

    remove_element_only_whitespace(root)
    return ET.canonicalize(ET.tostring(root, encoding="unicode"))


def _render_svg(data: bytes, density: int) -> tuple[tuple[int, int], bytes] | None:
    # Formatting whitespace between SVG elements is not rendered; remove it
    # because ImageMagick otherwise treats the Python serializer's line breaks
    # as text nodes in some SVGs. Whitespace inside element text remains intact.
    data = re.sub(rb">[ \t\r\n]+<", b"><", data)
    dimensions = subprocess.run(
        [
            "convert",
            "-background",
            "none",
            "-density",
            str(density),
            "svg:-",
            "-format",
            "%w %h",
            "info:",
        ],
        input=data,
        capture_output=True,
        check=False,
    )
    pixels = subprocess.run(
        [
            "convert",
            "-background",
            "none",
            "-density",
            str(density),
            "svg:-",
            "-depth",
            "8",
            "rgba:-",
        ],
        input=data,
        capture_output=True,
        check=False,
    )
    if dimensions.returncode != 0 or pixels.returncode != 0:
        return None
    try:
        width, height = (int(value) for value in dimensions.stdout.split())
    except (ValueError, TypeError):
        return None
    if len(pixels.stdout) != width * height * 4:
        return None
    return (width, height), pixels.stdout


def _pixel_difference_count(first: bytes, second: bytes) -> int:
    common_pixels = min(len(first), len(second)) // 4
    differing = sum(
        first[offset : offset + 4] != second[offset : offset + 4]
        for offset in range(0, common_pixels * 4, 4)
    )
    return differing + abs(len(first) - len(second)) // 4


def _names_digest(attachments: list[Attachment]) -> str:
    names = sorted(item["name"] for item in attachments)
    return _sha256(json.dumps(names, ensure_ascii=True).encode())


def _python_result(note_path: Path) -> ParityResult:
    result = collect_attachments(str(note_path))
    return {
        "body": result["body"],
        "attachments": [
            {"name": item["name"], "data": base64.b64decode(item["data_b64"])}
            for item in result["attachments"]
        ],
    }


def _go_result(note_path: Path) -> ParityResult:
    env = os.environ.copy()
    env["GO111MODULE"] = "on"
    # Keep GOPROXY and all other ambient Go environment settings unchanged.
    completed = subprocess.run(
        ["go", "run", str(GO_HELPER), str(note_path)],
        cwd=ROOT,
        env=env,
        capture_output=True,
        check=False,
    )
    if completed.returncode != 0:
        raise AssertionError(
            f"Go helper failed (exit={completed.returncode}; "
            f"stdout_bytes={len(completed.stdout)}; "
            f"stderr_bytes={len(completed.stderr)})"
        )
    try:
        result = cast(GoResult, json.loads(completed.stdout))
    except (UnicodeDecodeError, json.JSONDecodeError):
        raise AssertionError(
            f"Go helper returned invalid JSON (stdout_bytes={len(completed.stdout)})"
        ) from None
    return {
        "body": result["body"],
        "attachments": [
            {
                "name": item["name"],
                "data": base64.b64decode(item["data"], validate=True),
            }
            for item in result["attachments"]
        ],
    }


class TransitionParityTests(unittest.TestCase):
    def assert_note_parity(self, note_path: Path, label: str) -> None:
        python_result = _python_result(note_path)
        go_result = _go_result(note_path)

        python_body = _canonical_body(python_result["body"])
        go_body = _canonical_body(go_result["body"])
        mismatches = []
        if python_body != go_body:
            mismatches.append(
                f"body-xml mismatch "
                f"(python_bytes={len(python_body.encode())}, "
                f"go_bytes={len(go_body.encode())}, "
                f"python_sha256={_sha256(python_body.encode())}, "
                f"go_sha256={_sha256(go_body.encode())})"
            )

        python_attachments = python_result["attachments"]
        go_attachments = go_result["attachments"]
        if sorted(item["name"] for item in python_attachments) != sorted(
            item["name"] for item in go_attachments
        ):
            mismatches.append(
                "attachment-names mismatch "
                f"(python_count={len(python_attachments)}, "
                f"go_count={len(go_attachments)}, "
                f"python_names_sha256={_names_digest(python_attachments)}, "
                f"go_names_sha256={_names_digest(go_attachments)})"
            )
        else:
            python_by_name = {item["name"]: item["data"] for item in python_attachments}
            go_by_name = {item["name"]: item["data"] for item in go_attachments}
            source_mismatches = []
            svg_mismatches = []
            convert_available = shutil.which("convert") is not None
            for name in sorted(python_by_name):
                python_data = python_by_name[name]
                go_data = go_by_name[name]
                if name.lower().endswith(".svg"):
                    if not convert_available:
                        continue
                    for density in (96, 192):
                        python_render = _render_svg(python_data, density)
                        go_render = _render_svg(go_data, density)
                        if python_render is None or go_render is None:
                            svg_mismatches.append(f"density-{density}:renderer-error")
                            continue
                        python_dimensions, python_pixels = python_render
                        go_dimensions, go_pixels = go_render
                        if python_dimensions != go_dimensions:
                            svg_mismatches.append(
                                f"density-{density}:dimension-mismatch"
                                f"(python={python_dimensions[0]}x{python_dimensions[1]},"
                                f"go={go_dimensions[0]}x{go_dimensions[1]})"
                            )
                        if python_pixels != go_pixels:
                            svg_mismatches.append(
                                f"density-{density}:pixel-mismatch"
                                f"(different_pixels="
                                f"{_pixel_difference_count(python_pixels, go_pixels)})"
                            )
                elif name.lower().endswith((".png", ".canvas")):
                    if _sha256(python_data) != _sha256(go_data):
                        source_mismatches.append((_sha256(python_data), _sha256(go_data)))
            if source_mismatches:
                mismatches.append(
                    "source-attachment-bytes mismatch "
                    f"(count={len(source_mismatches)}, "
                    f"sha256={_sha256(repr(source_mismatches).encode())})"
                )
            if svg_mismatches:
                mismatches.append(
                    "svg-render mismatch "
                    f"(count={len(svg_mismatches)}, "
                    f"details={';'.join(svg_mismatches)})"
                )
        if mismatches:
            self.fail(f"{label}: " + "; ".join(mismatches))
        if (
            go_attachments
            and shutil.which("convert") is None
            and any(str(item["name"]).lower().endswith(".svg") for item in go_attachments)
        ):
            self.skipTest("ImageMagick convert unavailable; SVG visual comparison skipped")

    def test_curated_fixture_parity(self) -> None:
        self.assert_note_parity(CURATED_NOTE, "curated fixture")

    def test_transition_parity_fixtures(self) -> None:
        for note_path in TRANSITION_PARITY_NOTES:
            with self.subTest(fixture=note_path.stem):
                self.assert_note_parity(note_path, note_path.stem)

    @unittest.skipUnless(
        os.environ.get("OPC_TRANSITION_NOTE"),
        "OPC_TRANSITION_NOTE is not set",
    )
    def test_optional_user_note_parity(self) -> None:
        self.assert_note_parity(Path(os.environ["OPC_TRANSITION_NOTE"]), "optional note")
