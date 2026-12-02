from __future__ import annotations

import tempfile
import unittest
from base64 import b64encode
from pathlib import Path
from unittest.mock import patch

from obsidian_publish_confluence.convert import AttachmentJson
from obsidian_publish_confluence.publish import (
    Config,
    ConfluenceApiError,
    PageNotFoundError,
    check_kerberos,
    check_prereqs,
    create_page,
    fetch_page_details,
    fetch_page_storage_body,
    find_attachment_id_by_name,
    page_id_from_url,
    parse_json_response,
    preserve_inline_comment_markers,
    publish_markdown,
    read_frontmatter_notify_watchers,
    read_frontmatter_page_url,
    save_frontmatter_page_url,
    update_page,
    upload_attachments,
)


class PublishTests(unittest.TestCase):
    def test_config_requires_each_publish_setting(self) -> None:
        for config, setting in (
            (Config(None, "DOCS", "123"), "BASE_URL"),
            (Config("https://confluence.example.com", None, "123"), "SPACE"),
            (Config("https://confluence.example.com", "DOCS", None), "PARENT_ID"),
        ):
            with self.subTest(setting=setting), self.assertRaisesRegex(RuntimeError, setting):
                config.require_publish_config()

    def test_check_kerberos_reports_missing_ticket(self) -> None:
        with (
            patch(
                "obsidian_publish_confluence.publish.subprocess.run",
                return_value=type("Completed", (), {"returncode": 1})(),
            ),
            self.assertRaisesRegex(RuntimeError, "No Kerberos ticket"),
        ):
            check_kerberos()

    def test_parse_json_response_rejects_malformed_and_invalid_status(self) -> None:
        with self.assertRaisesRegex(RuntimeError, "empty response"):
            parse_json_response(" \n")
        with self.assertRaisesRegex(RuntimeError, "non-JSON response: <html>"):
            parse_json_response(" <html>")
        with self.assertRaisesRegex(ConfluenceApiError, "invalid status code"):
            parse_json_response('{"statusCode":"500"}')

    def test_fetch_page_details_surfaces_missing_version_and_title(self) -> None:
        config = Config("https://confluence.example.com", "DOCS", "123")
        with patch(
            "obsidian_publish_confluence.publish.confluence_get", return_value={"version": {}}
        ):
            with self.assertRaisesRegex(ConfluenceApiError, "valid version info"):
                fetch_page_details(config, "123")
        with patch(
            "obsidian_publish_confluence.publish.confluence_get",
            return_value={"version": {"number": 2}},
        ):
            with self.assertRaisesRegex(RuntimeError, "title info"):
                fetch_page_details(config, "123")

    def test_fetch_page_details_relabels_missing_mapped_page(self) -> None:
        config = Config("https://confluence.example.com", "DOCS", "123")
        with patch(
            "obsidian_publish_confluence.publish.confluence_get",
            side_effect=PageNotFoundError("missing", 404),
        ):
            with self.assertRaisesRegex(PageNotFoundError, "Mapped page ID 123"):
                fetch_page_details(config, "123")

    def test_fetch_page_storage_body_requires_storage_value(self) -> None:
        config = Config("https://confluence.example.com", "DOCS", "123")
        with patch(
            "obsidian_publish_confluence.publish.confluence_get",
            return_value={"body": {"storage": {}}},
        ):
            with self.assertRaisesRegex(ConfluenceApiError, "storage body"):
                fetch_page_storage_body(config, "123")

    def test_attachment_lookup_validates_results_and_id(self) -> None:
        config = Config("https://confluence.example.com", "DOCS", "123")
        with patch(
            "obsidian_publish_confluence.publish.confluence_get",
            return_value={"results": ["not an attachment"]},
        ):
            with self.assertRaisesRegex(ConfluenceApiError, "invalid attachment results"):
                find_attachment_id_by_name(config, "123", "image file.png")
        with patch(
            "obsidian_publish_confluence.publish.confluence_get",
            return_value={"results": [{"id": True}]},
        ):
            with self.assertRaisesRegex(ConfluenceApiError, "invalid attachment ID"):
                find_attachment_id_by_name(config, "123", "image.png")

    def test_upload_replaces_existing_attachment_after_conflict(self) -> None:
        config = Config("https://confluence.example.com", "DOCS", "123")
        attachment: AttachmentJson = {
            "name": "image.png",
            "data_b64": b64encode(b"image").decode("ascii"),
        }
        completed = [
            type("Completed", (), {"stdout": '{"message":"already exists"}\n400', "stderr": ""})(),
            type("Completed", (), {"stdout": "\n200", "stderr": ""})(),
        ]
        with (
            patch(
                "obsidian_publish_confluence.publish.subprocess.run", side_effect=completed
            ) as run,
            patch(
                "obsidian_publish_confluence.publish.delete_attachment_by_name",
                return_value=True,
            ) as delete,
        ):
            upload_attachments(config, "123", [attachment])
        self.assertEqual(run.call_count, 2)
        delete.assert_called_once_with(config, "123", "image.png")

    def test_upload_conflict_without_existing_attachment_surfaces_error(self) -> None:
        config = Config("https://confluence.example.com", "DOCS", "123")
        attachment: AttachmentJson = {
            "name": "image.png",
            "data_b64": b64encode(b"image").decode("ascii"),
        }
        with (
            patch(
                "obsidian_publish_confluence.publish.subprocess.run",
                return_value=type(
                    "Completed", (), {"stdout": '{"message":"bad request"}\n400', "stderr": ""}
                )(),
            ),
            patch(
                "obsidian_publish_confluence.publish.delete_attachment_by_name",
                return_value=False,
            ),
            self.assertRaisesRegex(ConfluenceApiError, r"HTTP 400.*bad request"),
        ):
            upload_attachments(config, "123", [attachment])

    def test_frontmatter_empty_url_and_unextractable_page_url_are_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            note = Path(tmp) / "note.md"
            note.write_text("---\nconfluence_url: ''\n---\n# hi\n", encoding="utf-8")
            with self.assertRaisesRegex(RuntimeError, "cannot be empty"):
                read_frontmatter_page_url(str(note))
        with self.assertRaisesRegex(RuntimeError, "Cannot extract"):
            page_id_from_url("https://confluence.example.com/display/DOCS/title")

    def test_save_frontmatter_adds_mapping_to_existing_frontmatter(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            note = Path(tmp) / "note.md"
            note.write_text("---\ntitle: Note\n---\n# hi\n", encoding="utf-8")
            save_frontmatter_page_url(str(note), "https://confluence.example.com/pages/123")
            result = note.read_text(encoding="utf-8")
        self.assertIn('confluence_url: "https://confluence.example.com/pages/123"', result)
        self.assertIn("title: Note", result)

    def test_prereqs_stops_when_parent_page_is_not_accessible(self) -> None:
        config = Config("https://confluence.example.com", "DOCS", "123")
        with (
            patch("obsidian_publish_confluence.publish.check_kerberos"),
            patch("obsidian_publish_confluence.publish.curl_status", return_value="403"),
            self.assertRaisesRegex(RuntimeError, "Cannot authenticate.*HTTP 403"),
        ):
            check_prereqs(config)

    def test_parse_json_response_surfaces_confluence_message(self) -> None:
        with self.assertRaises(ConfluenceApiError) as ctx:
            parse_json_response('{"statusCode":400,"message":"boom","reason":"Bad Request"}')
        self.assertIn("HTTP 400", str(ctx.exception))
        self.assertIn("boom", str(ctx.exception))

    def test_parse_json_response_marks_missing_pages(self) -> None:
        with self.assertRaises(PageNotFoundError):
            parse_json_response('{"statusCode":404,"message":"missing"}')

    def test_parse_json_response_rejects_non_object(self) -> None:
        with self.assertRaisesRegex(RuntimeError, "not an object"):
            parse_json_response("[]")

    def test_page_id_url_must_contain_numeric_id(self) -> None:
        with self.assertRaisesRegex(RuntimeError, "Invalid Confluence page ID"):
            page_id_from_url("https://confluence.example.com/pages/viewpage.action?pageId=abc")

    def test_create_page_rejects_invalid_response_id(self) -> None:
        config = Config("https://confluence.example.com", "DOCS", "123")
        with patch("obsidian_publish_confluence.publish.confluence_post", return_value={"id": []}):
            with self.assertRaisesRegex(ConfluenceApiError, "valid page ID"):
                create_page(config, "title", "body", "123", "DOCS")

    def test_create_page_notifies_watchers_by_default(self) -> None:
        config = Config("https://confluence.example.com", "DOCS", "123")
        with patch(
            "obsidian_publish_confluence.publish.confluence_post", return_value={"id": "456"}
        ) as confluence_post:
            create_page(config, "title", "body", "123", "DOCS")

        self.assertEqual(confluence_post.call_args.args[1], "/content")

    def test_create_page_can_disable_watcher_notifications(self) -> None:
        config = Config("https://confluence.example.com", "DOCS", "123")
        with patch(
            "obsidian_publish_confluence.publish.confluence_post", return_value={"id": "456"}
        ) as confluence_post:
            create_page(config, "title", "body", "123", "DOCS", notify_watchers=False)

        self.assertEqual(confluence_post.call_args.args[1], "/content?notifyWatchers=false")

    def test_update_page_rejects_invalid_response_version(self) -> None:
        config = Config("https://confluence.example.com", "DOCS", "123")
        with patch(
            "obsidian_publish_confluence.publish.confluence_put", return_value={"version": {}}
        ):
            with self.assertRaisesRegex(ConfluenceApiError, "valid version"):
                update_page(config, "123", "title", "body", 1)

    def test_update_page_notifies_watchers_by_default(self) -> None:
        config = Config("https://confluence.example.com", "DOCS", "123")
        with patch(
            "obsidian_publish_confluence.publish.confluence_put",
            return_value={"version": {"number": 2}},
        ) as confluence_put:
            update_page(config, "123", "title", "body", 1)

        self.assertEqual(confluence_put.call_args.args[1], "/content/123")

    def test_update_page_can_disable_watcher_notifications(self) -> None:
        config = Config("https://confluence.example.com", "DOCS", "123")
        with patch(
            "obsidian_publish_confluence.publish.confluence_put",
            return_value={"version": {"number": 2}},
        ) as confluence_put:
            update_page(config, "123", "title", "body", 1, notify_watchers=False)

        self.assertEqual(confluence_put.call_args.args[1], "/content/123?notifyWatchers=false")

    def test_inline_comment_marker_matches_exact_text(self) -> None:
        existing = (
            '<p><ac:inline-comment-marker ac:ref="uuid">Zero-Packager и точки '
            "расширения</ac:inline-comment-marker></p>"
        )
        self.assertEqual(
            preserve_inline_comment_markers(existing, "<p>Zero-Packager и точки расширения</p>"),
            '<p><ac:inline-comment-marker ac:ref="uuid">Zero-Packager и точки '
            "расширения</ac:inline-comment-marker></p>",
        )

    def test_inline_comment_marker_compares_entities_semantically(self) -> None:
        existing = (
            '<p><ac:inline-comment-marker ac:ref="uuid">A &amp; B</ac:inline-comment-marker></p>'
        )
        self.assertEqual(
            preserve_inline_comment_markers(existing, "<p>A &amp; B</p>"),
            '<p><ac:inline-comment-marker ac:ref="uuid">A &amp; B</ac:inline-comment-marker></p>',
        )

    def test_inline_comment_marker_is_not_guessed_when_ambiguous_or_missing(self) -> None:
        existing = '<p><ac:inline-comment-marker ac:ref="uuid">same</ac:inline-comment-marker></p>'
        ambiguous = "<p>same</p><p>same</p>"
        missing = "<p>changed</p>"
        with patch("obsidian_publish_confluence.publish.info") as info:
            preserved_ambiguous = preserve_inline_comment_markers(existing, ambiguous)
            self.assertEqual(preserved_ambiguous.count('ac:ref="uuid"'), 1)
            self.assertTrue(
                any("reattached to nearby text" in call.args[0] for call in info.call_args_list)
            )

            preserved_missing = preserve_inline_comment_markers(existing, missing)
            self.assertIn(
                '<ac:inline-comment-marker ac:ref="uuid">changed</ac:inline-comment-marker>',
                preserved_missing,
            )
            self.assertEqual(
                preserved_missing,
                '<p><ac:inline-comment-marker ac:ref="uuid">changed</ac:inline-comment-marker></p>',
            )
            self.assertTrue(
                any("reattached to nearby text" in call.args[0] for call in info.call_args_list)
            )

    def test_inline_comment_marker_without_surviving_text_keeps_original_anchor_text(self) -> None:
        existing = '<p><ac:inline-comment-marker ac:ref="uuid">gone</ac:inline-comment-marker></p>'
        with patch("obsidian_publish_confluence.publish.info") as info:
            result = preserve_inline_comment_markers(existing, "<p></p>")
        self.assertIn(
            '<p><ac:inline-comment-marker ac:ref="uuid">gone</ac:inline-comment-marker></p>', result
        )
        self.assertEqual(
            result,
            '<p></p><p><ac:inline-comment-marker ac:ref="uuid">gone</ac:inline-comment-marker></p>',
        )
        self.assertTrue(any("fallback paragraph" in call.args[0] for call in info.call_args_list))

    def test_malformed_existing_marker_with_ref_is_still_preserved(self) -> None:
        result = preserve_inline_comment_markers(
            '<p><ac:inline-comment-marker ac:ref="uuid">hello</p>', "<p>hello</p>"
        )
        self.assertIn('ac:ref="uuid"', result)

    def test_frontmatter_notify_watchers_defaults_to_true_and_reads_false(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            note = Path(tmp) / "note.md"
            note.write_text("---\ntitle: test\n---\n# hi\n", encoding="utf-8")
            self.assertTrue(read_frontmatter_notify_watchers(str(note)))

            note.write_text("---\nnotify_watchers: false\n---\n# hi\n", encoding="utf-8")
            self.assertFalse(read_frontmatter_notify_watchers(str(note)))

    def test_frontmatter_page_url_key_must_be_valid(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            note = Path(tmp) / "note.md"
            note.write_text("---\nconfluence_url\n---\n# hi\n", encoding="utf-8")

            with self.assertRaisesRegex(RuntimeError, "Invalid confluence_url"):
                read_frontmatter_page_url(str(note))

    def test_non_404_page_error_does_not_create_duplicate_page(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            note = Path(tmp) / "note.md"
            note.write_text(
                '---\nconfluence_url: "https://confluence.example.com/spaces/DOCS/pages/999"\n'
                "---\n# hi\n",
                encoding="utf-8",
            )
            config = Config(
                base_url="https://confluence.example.com",
                space="DOCS",
                parent_id="123",
            )

            with (
                patch("obsidian_publish_confluence.publish.check_prereqs"),
                patch(
                    "obsidian_publish_confluence.publish.fetch_page_details",
                    side_effect=ConfluenceApiError("HTTP 500; unavailable", 500),
                ),
                patch("obsidian_publish_confluence.publish.create_page") as create_page,
            ):
                with self.assertRaises(ConfluenceApiError):
                    publish_markdown(config, str(note))

            create_page.assert_not_called()

    def test_stale_frontmatter_mapping_creates_page_and_replaces_mapping(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            note = Path(tmp) / "note.md"
            note.write_text(
                '---\nconfluence_url: "https://confluence.example.com/pages/999"\n---\n# hi\n',
                encoding="utf-8",
            )
            config = Config("https://confluence.example.com", "DOCS", "123")

            with (
                patch("obsidian_publish_confluence.publish.check_prereqs"),
                patch(
                    "obsidian_publish_confluence.publish.fetch_page_details",
                    side_effect=PageNotFoundError("missing", 404),
                ),
                patch(
                    "obsidian_publish_confluence.publish.create_page", return_value="321"
                ) as create_page,
                patch("obsidian_publish_confluence.publish.upload_attachments"),
            ):
                result = publish_markdown(config, str(note))

            self.assertTrue(result.endswith("/pages/321"))
            create_page.assert_called_once()
            self.assertIn(
                'confluence_url: "https://confluence.example.com/spaces/DOCS/pages/321"',
                note.read_text(encoding="utf-8"),
            )

    def test_attachment_upload_failure_is_fatal_and_includes_response(self) -> None:
        config = Config(
            base_url="https://confluence.example.com",
            space="DOCS",
            parent_id="123",
        )
        attachment: AttachmentJson = {
            "name": "image.png",
            "data_b64": b64encode(b"image").decode("ascii"),
        }

        with patch(
            "obsidian_publish_confluence.publish.subprocess.run",
            return_value=type(
                "Completed", (), {"stdout": '{"message":"denied"}\n500', "stderr": ""}
            )(),
        ):
            with self.assertRaisesRegex(ConfluenceApiError, "denied"):
                upload_attachments(config, "123", [attachment])

    def test_dry_run_does_not_call_prereqs(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            note = Path(tmp) / "note.md"
            note.write_text("# hi\n", encoding="utf-8")
            config = Config(
                base_url="https://confluence.example.com",
                space="DOCS",
                parent_id="123",
            )

            with patch("obsidian_publish_confluence.publish.check_prereqs") as check_prereqs:
                result = publish_markdown(config, str(note), dry_run=True)

            self.assertEqual(result, "DRY-RUN")
            check_prereqs.assert_not_called()

    def test_frontmatter_page_url_updates_page(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            note = Path(tmp) / "note.md"
            note.write_text(
                '---\nconfluence_url: "https://confluence.example.com/spaces/DOCS/'
                'pages/999"\n---\n# hi\n',
                encoding="utf-8",
            )
            config = Config(
                base_url="https://confluence.example.com",
                space="DOCS",
                parent_id="123",
            )

            with (
                patch("obsidian_publish_confluence.publish.check_prereqs"),
                patch(
                    "obsidian_publish_confluence.publish.fetch_page_details",
                    return_value=(2, "Existing Confluence title"),
                ),
                patch(
                    "obsidian_publish_confluence.publish.fetch_page_storage_body",
                    return_value="<p>hi</p>",
                ),
                patch(
                    "obsidian_publish_confluence.publish.update_page", return_value=3
                ) as update_page,
                patch("obsidian_publish_confluence.publish.upload_attachments"),
            ):
                result = publish_markdown(config, str(note))

            self.assertTrue(result.endswith("/pages/999"))
            update_page.assert_called_once()
            self.assertEqual(update_page.call_args.args[2], "Existing Confluence title")
            self.assertTrue(update_page.call_args.args[5])
            self.assertIn("confluence_url:", note.read_text(encoding="utf-8"))

    def test_update_payload_contains_reanchored_inline_comment(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            note = Path(tmp) / "note.md"
            note.write_text(
                '---\nconfluence_url: "https://confluence.example.com/pages/999"\n---\n# hi\n',
                encoding="utf-8",
            )
            config = Config("https://confluence.example.com", "DOCS", "123")
            with (
                patch("obsidian_publish_confluence.publish.check_prereqs"),
                patch(
                    "obsidian_publish_confluence.publish.fetch_page_details",
                    return_value=(2, "Existing"),
                ),
                patch(
                    "obsidian_publish_confluence.publish.fetch_page_storage_body",
                    return_value=(
                        '<p><ac:inline-comment-marker ac:ref="uuid">hello'
                        "</ac:inline-comment-marker></p>"
                    ),
                ),
                patch(
                    "obsidian_publish_confluence.publish.collect_attachments",
                    return_value={"body": "<p>hello</p>", "attachments": []},
                ),
                patch(
                    "obsidian_publish_confluence.publish.confluence_put",
                    return_value={"version": {"number": 3}},
                ) as confluence_put,
                patch("obsidian_publish_confluence.publish.upload_attachments"),
            ):
                publish_markdown(config, str(note))

            payload = confluence_put.call_args.args[2]
            self.assertEqual(
                payload["body"]["storage"]["value"],
                '<p><ac:inline-comment-marker ac:ref="uuid">hello</ac:inline-comment-marker></p>',
            )

    def test_update_uses_nearby_fallback_when_comment_cannot_be_reanchored(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            note = Path(tmp) / "note.md"
            note.write_text(
                '---\nconfluence_url: "https://confluence.example.com/pages/999"\n---\n# changed\n',
                encoding="utf-8",
            )
            config = Config("https://confluence.example.com", "DOCS", "123")
            with (
                patch("obsidian_publish_confluence.publish.check_prereqs"),
                patch(
                    "obsidian_publish_confluence.publish.fetch_page_details",
                    return_value=(2, "Existing"),
                ),
                patch(
                    "obsidian_publish_confluence.publish.fetch_page_storage_body",
                    return_value=(
                        '<p><ac:inline-comment-marker ac:ref="uuid">old text'
                        "</ac:inline-comment-marker></p>"
                    ),
                ),
                patch(
                    "obsidian_publish_confluence.publish.collect_attachments",
                    return_value={"body": "<p>new text survives</p>", "attachments": []},
                ),
                patch(
                    "obsidian_publish_confluence.publish.confluence_put",
                    return_value={"version": {"number": 3}},
                ) as confluence_put,
            ):
                publish_markdown(config, str(note))

            payload = confluence_put.call_args.args[2]
            updated_body = payload["body"]["storage"]["value"]
            self.assertIn('ac:ref="uuid"', updated_body)
            self.assertIn("<ac:inline-comment-marker", updated_body)

    def test_cli_page_url_is_saved_to_frontmatter(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            note = Path(tmp) / "note.md"
            note.write_text("# hi\n", encoding="utf-8")
            config = Config(
                base_url="https://confluence.example.com",
                space="DOCS",
                parent_id="123",
            )

            with (
                patch("obsidian_publish_confluence.publish.check_prereqs"),
                patch(
                    "obsidian_publish_confluence.publish.fetch_page_details",
                    return_value=(2, "Existing Confluence title"),
                ),
                patch(
                    "obsidian_publish_confluence.publish.fetch_page_storage_body",
                    return_value="<p>hi</p>",
                ),
                patch("obsidian_publish_confluence.publish.update_page", return_value=3),
                patch("obsidian_publish_confluence.publish.upload_attachments"),
            ):
                result = publish_markdown(
                    config,
                    str(note),
                    page_url="https://confluence.example.com/pages/viewpage.action?pageId=456",
                )

            self.assertTrue(result.endswith("/pages/456"))
            self.assertIn(
                'confluence_url: "https://confluence.example.com/spaces/DOCS/pages/456"',
                note.read_text(encoding="utf-8"),
            )

    def test_created_page_url_is_saved_to_frontmatter(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            note = Path(tmp) / "note.md"
            note.write_text("# hi\n", encoding="utf-8")
            config = Config(
                base_url="https://confluence.example.com",
                space="DOCS",
                parent_id="123",
            )

            with (
                patch("obsidian_publish_confluence.publish.check_prereqs"),
                patch(
                    "obsidian_publish_confluence.publish.create_page", return_value="321"
                ) as create_page,
                patch("obsidian_publish_confluence.publish.upload_attachments"),
            ):
                result = publish_markdown(config, str(note))

            self.assertTrue(result.endswith("/pages/321"))
            self.assertTrue(create_page.call_args.args[5])
            self.assertIn(
                'confluence_url: "https://confluence.example.com/spaces/DOCS/pages/321"',
                note.read_text(encoding="utf-8"),
            )

    def test_frontmatter_false_is_carried_to_create_and_update(self) -> None:
        config = Config("https://confluence.example.com", "DOCS", "123")
        with tempfile.TemporaryDirectory() as tmp:
            note = Path(tmp) / "note.md"
            note.write_text("---\nnotify_watchers: false\n---\n# hi\n", encoding="utf-8")
            with (
                patch("obsidian_publish_confluence.publish.check_prereqs"),
                patch(
                    "obsidian_publish_confluence.publish.create_page", return_value="321"
                ) as create,
                patch("obsidian_publish_confluence.publish.upload_attachments"),
            ):
                publish_markdown(config, str(note))
            self.assertFalse(create.call_args.args[5])

            note.write_text(
                "---\nnotify_watchers: false\n"
                'confluence_url: "https://confluence.example.com/pages/999"\n---\n# hi\n',
                encoding="utf-8",
            )
            with (
                patch("obsidian_publish_confluence.publish.check_prereqs"),
                patch(
                    "obsidian_publish_confluence.publish.fetch_page_details",
                    return_value=(2, "title"),
                ),
                patch(
                    "obsidian_publish_confluence.publish.fetch_page_storage_body",
                    return_value="<p>hi</p>",
                ),
                patch("obsidian_publish_confluence.publish.update_page", return_value=3) as update,
                patch("obsidian_publish_confluence.publish.upload_attachments"),
            ):
                publish_markdown(config, str(note))
            self.assertFalse(update.call_args.args[5])


if __name__ == "__main__":
    unittest.main()
