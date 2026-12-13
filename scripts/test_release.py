import json
import subprocess
import unittest
from threading import Barrier
from unittest.mock import patch

import release
from version import ROOT


class ReleaseTests(unittest.TestCase):
    def setUp(self):
        self.target = release.Release("owner", "1.2.3", "tested")
        self.images = {"amd64": "digest-a", "aarch64": "digest-b"}

    @patch("release.run")
    def test_development_cannot_promote(self, run):
        candidate = release.Release("owner", "1.2.3-dev.1", "tested")
        with self.assertRaisesRegex(ValueError, "development"):
            candidate.promote()
        run.assert_not_called()

    @patch("release.run")
    def test_publish_uses_full_package_tag(self, run):
        for package in ("1.2.3-dev.10", "1.2.3"):
            target = release.Release("owner", package, "tested")
            with patch.object(target, "inspect_all", side_effect=[
                    dict.fromkeys(release.ARCHES), self.images]), \
                    patch.object(target, "inspect", return_value=None), \
                    patch.object(target, "tag") as tag:
                target.publish()
                for arch, repo in target.repos.items():
                    run.assert_any_call("crane", "push", f"image-{arch}.tar", f"{repo}:{package}")
                tag.assert_called_once_with(self.images, "develop")

    @patch("release.subprocess.run")
    def test_only_explicit_miss_allows_new_version(self, command):
        for reason in ("timeout", "UNAUTHORIZED", "404", "MANIFEST_UNKNOWN: missing"):
            command.return_value = subprocess.CompletedProcess([], 1, "", reason)
            if reason.startswith("MANIFEST_UNKNOWN"):
                self.assertIsNone(release.digest("ref", optional=True))
            else:
                self.assertRaises(RuntimeError, release.digest, "ref", True)
            self.assertRaises(RuntimeError, release.digest, "ref")

    @patch("release.run")
    def test_matching_run_needs_no_artifacts(self, run):
        candidate = dict(head_sha="tested", head_branch="develop", event="push",
                         conclusion="success")
        for change in ({"head_sha": "other"}, {"head_branch": "main"},
                       {"event": "pull_request"}, {"conclusion": "failure"}):
            run.return_value = json.dumps({"workflow_runs": [dict(candidate, **change)]})
            self.assertRaises(ValueError, self.target.promote)
        run.reset_mock()
        run.return_value = json.dumps({"workflow_runs": [candidate]})
        release.verify_development_run("tested")
        run.assert_called_once()
        self.assertIn("homeassistant-app.yml/runs", run.call_args.args[2])

    @patch("release.run")
    def test_unavailable_verification_blocks_writes(self, run):
        run.side_effect = OSError("GitHub unavailable")
        self.assertRaises(OSError, self.target.promote)
        run.assert_called_once()
        with patch("release.verify_development_run"), patch("release.digest", side_effect=OSError):
            self.assertRaises(RuntimeError, self.target.promote)
        run.assert_called_once()

    @patch("release.verify_development_run")
    @patch("release.digest", return_value="existing")
    @patch("release.run")
    def test_invalid_second_image_blocks_all_writes(self, run, digest, verify):
        for field in ("revision", "version", "architecture", "os", "missing"):
            def config(tool, command, ref):
                amd = "amd64" in ref
                labels = {"org.opencontainers.image.revision": "tested",
                          "org.opencontainers.image.version": "1.2.3"}
                data = {"architecture": "amd64" if amd else "arm64", "os": "linux",
                        "config": {"Labels": labels}}
                if not amd:
                    if field == "missing":
                        labels.clear()
                    elif field in data:
                        data[field] = "wrong"
                    else:
                        labels["org.opencontainers.image." + field] = "other"
                return json.dumps(data)

            run.side_effect = config
            for operation in (self.target.publish, self.target.promote):
                with self.assertRaisesRegex(RuntimeError, "aarch64"):
                    operation()
            self.assertTrue(all(call.args[1] == "config" for call in run.call_args_list))

    @patch("release.subprocess.run")
    def test_invalid_digest(self, command):
        command.return_value = subprocess.CompletedProcess([], 0, "sha256:bad", "")
        self.assertRaises(ValueError, release.digest, "image", True)

    def test_partial_publication_and_retry(self):
        published = {}
        verified = set()
        both = Barrier(2, timeout=5)
        first = True

        def inspect(arch, optional=False):
            if not optional:
                self.assertEqual(published, self.images)
                verified.add(arch)
            return published.get(arch)

        def crane(tool, action, archive, ref):
            if action == "push":
                arch = archive[6:-4]
                if first:
                    both.wait()
                    if arch == "aarch64":
                        raise OSError("interrupted")
                self.assertNotIn(arch, published)
                published[arch] = self.images[arch]
            else:
                self.assertEqual(verified, set(release.ARCHES))
                self.assertEqual(ref, "develop")
                both.wait()

        with patch.object(self.target, "inspect", side_effect=inspect), \
                patch("release.run", side_effect=crane), \
                patch("release.digest", side_effect=self.tag_digest):
            with self.assertRaisesRegex(RuntimeError, "interrupted"):
                self.target.publish()
            self.assertEqual(published, {"amd64": "digest-a"})
            first = False
            self.target.publish()
            self.target.publish()

    def tag_digest(self, ref):
        return self.images["amd64" if "amd64" in ref else "aarch64"]

    @patch("release.verify_development_run")
    def test_promotion_uses_resolved_digests_and_recovers(self, verify):
        latest = {}
        both = Barrier(2, timeout=5)
        first = True

        def update(tool, action, source, tag):
            self.assertEqual((tool, action, tag), ("crane", "tag", "latest"))
            repo, value = source.split("@")
            self.assertEqual(value, self.tag_digest(repo))
            both.wait()
            if first and "aarch64" in repo:
                raise OSError("tag failed")
            latest[repo + ":latest"] = value

        with patch.object(self.target, "inspect_all", return_value=self.images.copy()), \
                patch("release.run", side_effect=update), \
                patch("release.digest", side_effect=lambda ref: latest.get(ref, "moved")) as digest:
            with self.assertRaisesRegex(RuntimeError, "tag failed"):
                self.target.promote()
            self.assertEqual(len(latest), 1)
            first = False
            self.target.promote()
            self.assertEqual(len(latest), 2)
            digest.side_effect = lambda ref: "wrong"
            with self.assertRaisesRegex(RuntimeError, "Digest mismatch"):
                self.target.promote()

    def test_workflow_boundaries(self):
        workflow = (ROOT / ".github/workflows" / release.WORKFLOW).read_text()
        self.assertEqual(workflow.split("on:\n", 1)[1].split("\n\n")[0],
                         "  push:\n    branches: [develop, main]")
        validation, writes = workflow.split("\n  publish:\n")
        publish, promote = writes.split("\n  promote:\n")
        self.assertNotIn("packages: write", validation)
        self.assertNotIn("needs:", validation)
        self.assertEqual(validation.count("cancel-in-progress: true"), 4)
        self.assertIn("needs: [checks, dashboard, mqtt, build]", publish)
        self.assertIn("refs/heads/main", promote)
        self.assertNotIn("release.json", workflow)
        self.assertNotIn("download-artifact", promote)
        self.assertNotIn("build-push-action", writes)
        self.assertNotIn("cancel-in-progress: true", writes)
