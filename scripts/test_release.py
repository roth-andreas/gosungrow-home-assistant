import json
import subprocess
import unittest
from unittest.mock import patch

import release


class ReleaseTests(unittest.TestCase):
    def setUp(self):
        self.target = release.Release("owner", "1.2.3", "tested")
        self.images = {"amd64": "digest-a", "aarch64": "digest-b"}
        self.proof = self.target.record(self.images)

    def test_manual_versions(self):
        for version in ("1.2.3", "1.2.3-1", "1.2.4"):
            with patch.object(release.Path, "read_text", side_effect=[
                    f"version: {version}", 'BinaryVersion = "1.2.3"']):
                if version == "1.2.4":
                    self.assertRaises(ValueError, release.read_version)
                else:
                    self.assertEqual(release.read_version(), version)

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
    @patch("release.digest", return_value="existing")
    def test_conflicting_second_architecture_blocks_all_writes(self, digest, run):
        def config(tool, command, ref):
            self.assertEqual(command, "config")
            amd = "amd64" in ref
            labels = {"org.opencontainers.image.revision": "tested" if amd else "other",
                      "org.opencontainers.image.version": "1.2.3"}
            return json.dumps({"architecture": "amd64" if amd else "arm64",
                               "os": "linux", "config": {"Labels": labels}})
        run.side_effect = config
        self.assertRaises(ValueError, self.target.publish)
        self.assertEqual(run.call_count, 2)

    @patch("release.run")
    def test_publish_and_partial_retry(self, run):
        for count in range(3):
            run.reset_mock()
            prior = {a: d if i < count else None
                     for i, (a, d) in enumerate(self.images.items())}
            with patch.object(self.target, "inspect_all", side_effect=[prior, self.images]), \
                    patch.object(self.target, "inspect", return_value=None), \
                    patch.object(self.target, "tag") as tag:
                self.assertEqual(self.target.publish(), self.proof)
                tag.assert_called_once_with(self.images, "develop")
                self.assertEqual(run.call_count, 2 - count)
                for call in run.call_args_list:
                    self.assertTrue(call.args[-1].endswith(":1.2.3"))

    @patch("release.run", return_value='{"workflow_runs":[]}')
    def test_no_successful_run(self, run):
        self.assertRaises(ValueError, self.target.promote)

    @patch("release.run")
    def test_evidence_from_exact_successful_attempt(self, run):
        candidate = dict(head_sha="tested", head_branch="develop", event="push",
                         conclusion="success", id=42, run_attempt=3)

        def gh(*args):
            if args[1] == "api":
                self.assertIn("head_sha=tested", args[2])
                return json.dumps({"workflow_runs": [
                    dict(candidate, conclusion="failure", id=40),
                    dict(candidate, head_sha="newer", id=41), candidate]})
            self.assertEqual(args[:-1], ("gh", "run", "download", "42",
                                        "--name", "release-3", "--dir"))
            (release.Path(args[-1]) / "release.json").write_text(json.dumps(self.proof))

        run.side_effect = gh
        self.assertEqual(release.evidence("tested"), self.proof)

    @patch("release.evidence")
    @patch("release.run")
    def test_bad_evidence_never_tags(self, run, evidence):
        with patch.object(self.target, "inspect_all", return_value=self.images):
            for change in ({"commit": "other"}, {"version": "2"}, {"images": {}},
                           {"images": dict(self.images, aarch64="changed")}):
                evidence.return_value = dict(self.proof, **change)
                self.assertRaises(ValueError, self.target.promote)
        run.assert_not_called()

    @patch("release.evidence")
    @patch("release.run")
    def test_promote_by_digest_and_verify_both_tags(self, run, evidence):
        evidence.return_value = self.proof
        with patch.object(self.target, "inspect_all", return_value=self.images), \
                patch("release.digest", side_effect=self.images.values()) as digest:
            self.target.promote()
            for arch, value in self.images.items():
                repo = self.target.repos[arch]
                run.assert_any_call("crane", "tag", f"{repo}@{value}", "latest")
                digest.assert_any_call(f"{repo}:latest")
            digest.side_effect = ["digest-a", "wrong"]
            self.assertRaises(ValueError, self.target.promote)

    def test_workflow_boundaries(self):
        workflow = (release.ROOT / ".github/workflows" / release.WORKFLOW).read_text()
        self.assertEqual(workflow.split("on:\n", 1)[1].split("\n\n")[0],
                         "  push:\n    branches: [develop, main]")
        validation, writes = workflow.split("\n  publish:\n")
        publish, promote = writes.split("\n  promote:\n")
        self.assertNotIn("packages: write", validation)
        self.assertNotIn("needs:", validation)
        self.assertEqual(validation.count("cancel-in-progress: true"), 4)
        self.assertIn("needs: [checks, dashboard, mqtt, build]", publish)
        self.assertIn("refs/heads/main", promote)
        self.assertNotIn("build-push-action", writes)
        self.assertNotIn("cancel-in-progress: true", writes)
