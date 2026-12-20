"""Exercise CI image decisions through the public CLI and real Git diffs."""

from pathlib import Path
import ast
import runpy
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "scripts"))
import release_notes
import sandbox_source

FLAGS = ("go", "scripts", "pi", "infra", "tools")
# A full run selects every job; the tools lane follows only a pull request's
# lane-eligible lock change, so it stays off here.
FULL = {"go": "true", "scripts": "true", "pi": "true", "infra": "true", "tools": "false"}


class ClassifierAcceptanceTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.repo = Path(temporary.name) / "repository with spaces"
        self.repo.mkdir()
        self.git("init", "-q")
        self.base = self.commit()

    def git(self, *args):
        return subprocess.run(
            ["git", *args], cwd=self.repo, check=True, capture_output=True,
        ).stdout.decode().strip()

    def commit(self):
        self.git("add", "--all")
        self.git("-c", "user.name=Acceptance", "-c", "user.email=test@example.invalid",
                 "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-qm", "Fixture")
        return self.git("rev-parse", "HEAD")

    def write(self, name):
        target = self.repo / name
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text("fixture content\n")

    def run_cli(self, *args):
        return subprocess.run(
            [sys.executable, str(ROOT / "scripts/ci-classify.py"),
             "--repo", str(self.repo), *args],
            capture_output=True, text=True, timeout=15,
        )

    def decision(self, base, head):
        result = self.run_cli("--event", "pull_request", "--base=" + base, "--head=" + head)
        self.assertEqual(result.returncode, 0, result.stderr)
        lines = result.stdout.splitlines(keepends=True)
        self.assertEqual(len(lines), 8, result.stdout)
        self.assertIn(lines[2], ("docs_only=true\n", "docs_only=false\n"))
        return "".join(lines[:2])

    def docs_only(self, base, head, *args):
        result = self.run_cli("--event", "pull_request", "--base=" + base,
                              "--head=" + head, *args)
        self.assertEqual(result.returncode, 0, result.stderr)
        lines = result.stdout.splitlines(keepends=True)
        self.assertEqual(len(lines), 8, result.stdout)
        return lines[2]

    def job_flags(self, base, head, *args, event="pull_request"):
        result = self.run_cli("--event", event, "--base=" + base,
                              "--head=" + head, *args)
        self.assertEqual(result.returncode, 0, result.stderr)
        lines = result.stdout.splitlines(keepends=True)
        self.assertEqual(len(lines), 8, result.stdout)
        return dict(line.rstrip("\n").split("=", 1) for line in lines[3:])

    def assert_builds(self, base, head):
        self.assertEqual(self.decision(base, head),
                         "images=true\nreason=shipped-or-unknown-path\n")

    def test_only_readme_and_top_level_markdown_can_skip(self):
        for name in ("README.md", "docs/operator-chat.md", "docs/new guide.md"):
            self.write(name)
        head = self.commit()
        self.assertEqual(self.decision(self.base, head),
                         "images=false\nreason=safe-docs-only\n")
        self.assertEqual(self.docs_only(self.base, head), "docs_only=true\n")

    def test_optional_onboarding_and_other_safe_docs_skip_full_pr_checks(self):
        for name in ("docs/quickstart.md", "CLA.md", "CONTRIBUTING.md",
                     ".github/PULL_REQUEST_TEMPLATE.md"):
            with self.subTest(path=name):
                self.write(name)
                head = self.commit()
                self.assertEqual(self.decision(self.base, head),
                                 "images=false\nreason=safe-docs-only\n")
                self.assertEqual(self.docs_only(self.base, head), "docs_only=true\n")
                self.assertEqual(self.job_flags(self.base, head),
                                 {name: "false" for name in FLAGS})

    def test_docs_only_does_not_hide_a_shipped_or_ci_change(self):
        self.write("docs/quickstart.md")
        docs = self.commit()
        for name in ("docs/skills/pairtask/SKILL.md", "docs/nested/guide.md",
                     "docs/diagram.svg", "cmd/broker/main.go",
                     "scripts/ci-classify.py", ".github/workflows/ci.yml",
                     "go.mod"):
            with self.subTest(path=name):
                self.git("reset", "--hard", docs)
                self.write(name)
                head = self.commit()
                self.assertEqual(self.docs_only(self.base, head), "docs_only=false\n")

    def test_chat_only_exception_does_not_skip_full_pr_checks(self):
        self.write("docs/quickstart.md")
        self.write("internal/chat/view.go")
        head = self.commit()
        self.assertEqual(self.decision(self.base, head),
                         "images=false\nreason=safe-chat-only\n")
        self.assertEqual(self.docs_only(self.base, head), "docs_only=false\n")

    def test_docs_only_respects_force_and_diff_errors(self):
        self.write("docs/quickstart.md")
        head = self.commit()
        self.assertEqual(self.docs_only(self.base, head, "--force-full"),
                         "docs_only=false\n")
        self.assertEqual(self.docs_only("missing-base", head), "docs_only=false\n")

    def test_docs_only_main_push_skips_builds_and_release_inputs(self):
        self.write("docs/quickstart.md")
        self.write("docs/slack-notifications.md")
        self.write("README.md")
        head = self.commit()
        result = self.run_cli("--event", "push", "--ref", "refs/heads/main",
                              "--base", self.base, "--head", head)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout,
                         "images=false\nreason=safe-docs-only\ndocs_only=true\n"
                         "go=false\nscripts=false\npi=false\ninfra=false\ntools=false\n")

    def test_release_notes_alone_reach_the_main_build(self):
        self.write(release_notes.SOURCE)
        head = self.commit()
        result = self.run_cli("--event", "push", "--ref", "refs/heads/main",
                              "--base", self.base, "--head", head)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("images=true\n", result.stdout)
        self.assertIn("docs_only=false\n", result.stdout)
        self.assertEqual(self.job_flags(self.base, head), FULL)

    def test_notes_are_outside_the_workflow_push_filters(self):
        workflow = (ROOT / ".github/workflows/ci.yml").read_text()
        ignore = workflow.split("paths-ignore:", 1)[1].splitlines()[0].strip()
        for pattern in ast.literal_eval(ignore):
            self.assertFalse(Path(release_notes.SOURCE).match(pattern), pattern)
        self.assertIn("PUSH_BASE: ${{ github.event.before }}", workflow)
        self.assertIn('"$GITHUB_REF" == refs/heads/main ]]; then args+=(--release-base "$PUSH_BASE")', workflow)

    def test_main_push_with_code_then_docs_still_builds(self):
        self.write("cmd/broker/main.go")
        self.commit()
        self.write("docs/quickstart.md")
        head = self.commit()
        result = self.run_cli("--event", "push", "--ref", "refs/heads/main",
                              "--base", self.base, "--head", head)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout,
                         "images=true\nreason=event-always-builds\ndocs_only=false\n"
                         "go=true\nscripts=true\npi=true\ninfra=true\ntools=false\n")

    def test_main_push_with_unreadable_diff_builds(self):
        self.write("docs/quickstart.md")
        head = self.commit()
        for base, finish in (("missing-before", head), (self.base, "missing-head")):
            with self.subTest(base=base, head=finish):
                result = self.run_cli("--event", "push", "--ref", "refs/heads/main",
                                      "--base", base, "--head", finish)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(result.stdout,
                                 "images=true\nreason=diff-failed\ndocs_only=false\n"
                                 "go=true\nscripts=true\npi=true\ninfra=true\ntools=false\n")

    def test_only_main_push_may_skip_docs_builds(self):
        self.write("docs/quickstart.md")
        head = self.commit()
        for event, ref in (("push", "refs/tags/workspace-v1.2.3"),
                           ("push", "refs/heads/feature"),
                           ("workflow_dispatch", "refs/heads/main")):
            with self.subTest(event=event, ref=ref):
                result = self.run_cli("--event", event, "--ref", ref,
                                      "--base", self.base, "--head", head)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(result.stdout,
                                 "images=true\nreason=event-always-builds\ndocs_only=false\n"
                                 "go=true\nscripts=true\npi=true\ninfra=true\ntools=false\n")

    def test_main_docs_push_can_be_forced_to_build(self):
        self.write("docs/quickstart.md")
        head = self.commit()
        result = self.run_cli("--event", "push", "--ref", "refs/heads/main",
                              "--base", self.base, "--head", head, "--force-full")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout,
                         "images=true\nreason=forced-full\ndocs_only=false\n"
                         "go=true\nscripts=true\npi=true\ninfra=true\ntools=false\n")

    def test_workflow_wires_main_push_diff_and_filters_safe_docs(self):
        workflow = (ROOT / ".github/workflows/ci.yml").read_text()
        self.assertIn("BASE: ${{ github.event.pull_request.base.sha || github.event.before }}", workflow)
        self.assertIn("REF: ${{ github.ref }}", workflow)
        self.assertIn('ci-classify.py --event "$EVENT" --ref "$REF" --base "$BASE"', workflow)
        push = workflow.split("  push:\n", 1)[1].split("  workflow_dispatch:\n", 1)[0]
        ignore = push.split("paths-ignore:", 1)[1].splitlines()[0].strip()
        policy_docs = runpy.run_path(str(ROOT / "scripts/ci-classify.py"))["POLICY_DOCS"]
        self.assertEqual(ast.literal_eval(ignore), [*policy_docs, "docs/*.md"])
        concurrency = workflow.split("concurrency:", 1)[1].split("jobs:", 1)[0]
        self.assertIn("group: ci-${{ github.ref }}", concurrency)
        self.assertIn("cancel-in-progress: ${{ github.event_name == 'pull_request' }}", concurrency)

    def test_only_jobs_for_changed_known_paths_are_selected(self):
        cases = {
            "docs/quickstart.md": (),
            "README.md": (),
            "cmd/broker/main.go": ("go", "scripts"),
            "go.mod": ("go", "scripts"),
            "testdata/pairing_name_vectors.json": ("go", "scripts"),
            "internal/chat/testdata/formatting-guide-message.txt": ("go", "scripts"),
            "scripts/sandbox-classifier.py": ("scripts",),
            "integrations/pi/package.json": ("pi",),
            "infra/image/install.sh": ("scripts", "infra"),
            "scripts/base-image-mirror.py": ("scripts", "infra"),
            "docs/skills/pairtask/SKILL.md": ("scripts", "infra"),
        }
        names = FLAGS
        for path, selected in cases.items():
            with self.subTest(path=path):
                self.git("reset", "--hard", self.base)
                self.write(path)
                actual = self.job_flags(self.base, self.commit())
                self.assertEqual(actual, {name: "true" if name in selected else "false"
                                          for name in names})

    def test_combined_known_paths_select_the_union_of_jobs(self):
        for path in ("docs/quickstart.md", "cmd/broker/main.go",
                     "scripts/sandbox-classifier.py", "integrations/pi/package.json",
                     "infra/image/install.sh"):
            self.write(path)
        actual = self.job_flags(self.base, self.commit())
        self.assertEqual(actual, FULL)

    def test_pi_source_still_builds_its_shipped_optional_bundle(self):
        # integrations/pi/index.ts is an input to sandbox_bundles.py's Pi
        # bundle, which the image jobs build and prove before release.
        self.write("integrations/pi/index.ts")
        head = self.commit()
        self.assert_builds(self.base, head)
        self.assertEqual(self.job_flags(self.base, head),
                         {"go": "false", "scripts": "false", "pi": "true", "infra": "false", "tools": "false"})

    def test_ci_or_unknown_paths_force_every_job_even_with_docs(self):
        self.write("docs/quickstart.md")
        docs = self.commit()
        for path in (".github/workflows/ci.yml", "scripts/ci-classify.py",
                     "scripts/tests/test_ci_classify_acceptance.py",
                     "scripts/sandbox_source.py", "LICENSE",
                     "go.mod.backup", "go.sum.notes",
                     "integrations/other/new-plugin.ts"):
            with self.subTest(path=path):
                self.git("reset", "--hard", docs)
                self.write(path)
                actual = self.job_flags(self.base, self.commit())
                self.assertEqual(actual, FULL)

    def test_force_or_unreadable_diff_selects_every_job(self):
        self.write("docs/quickstart.md")
        head = self.commit()
        for base, flags in ((self.base, ("--force-full",)), ("missing-base", ())):
            with self.subTest(base=base, flags=flags):
                self.assertEqual(self.job_flags(base, head, *flags),
                                 FULL)

    def test_unknown_or_shipped_paths_build_even_with_safe_docs(self):
        # Keep the safe companion distinct from readme.md on macOS too.
        self.write("docs/safe-guide.md")
        for name in ("internal/example.go", "scripts/tool.py", "infra/image/install.sh",
                     ".github/workflows/ci.yml", "go.mod", "LICENSE", "readme.md",
                     "docs/nested/guide.md", "docs/diagram.svg", "docs/guide.MD",
                     "docs/skills/pairtask/SKILL.md"):
            with self.subTest(path=name):
                self.write(name)
                self.assert_builds(self.base, self.commit())
                (self.repo / name).unlink()

    def test_all_shipped_markdown_still_requires_images(self):
        # Derive these inputs from the actual archive, so a new shipped doc
        # cannot silently become eligible for the documentation shortcut.
        paths = [path for path in sandbox_source.RECIPE_PATHS if path.endswith(".md")]
        paths += [path + "/README.md" for path in sandbox_source.APP_PATHS
                  if (ROOT / path).is_dir()]
        for name in paths:
            with self.subTest(path=name):
                self.write(name)
                self.assert_builds(self.base, self.commit())
                (self.repo / name).unlink()

    def test_deletion_uses_the_deleted_path(self):
        for name in ("docs/old.md", "infra/image/old.sh"):
            self.write(name)
        before = self.commit()
        (self.repo / "docs/old.md").unlink()
        docs_deleted = self.commit()
        self.assertEqual(self.decision(before, docs_deleted),
                         "images=false\nreason=safe-docs-only\n")
        (self.repo / "infra/image/old.sh").unlink()
        self.assert_builds(docs_deleted, self.commit())

    def test_rename_checks_both_old_and_new_path(self):
        self.write("infra/image/recipe.sh")
        before = self.commit()
        (self.repo / "docs").mkdir()
        (self.repo / "infra/image/recipe.sh").rename(self.repo / "docs/recipe.md")
        renamed = self.commit()
        self.assert_builds(before, renamed)
        self.assert_builds(renamed, before)

    def test_safe_doc_rename_can_skip(self):
        self.write("docs/before.md")
        before = self.commit()
        (self.repo / "docs/before.md").rename(self.repo / "docs/after.md")
        self.assertEqual(self.decision(before, self.commit()),
                         "images=false\nreason=safe-docs-only\n")

    def test_whitespace_in_paths_is_not_a_diff_delimiter(self):
        for name in ("docs/space name.md", "docs/tab\tname.md", "docs/line\nname.md"):
            self.write(name)
        docs = self.commit()
        self.assertEqual(self.decision(self.base, docs),
                         "images=false\nreason=safe-docs-only\n")
        self.write("unknown\nREADME.md")
        self.assert_builds(docs, self.commit())

    def test_full_diff_includes_changes_before_the_last_commit(self):
        self.write("cmd/main.go")
        self.commit()
        self.write("README.md")
        self.assert_builds(self.base, self.commit())

    def test_valid_empty_diff_can_skip(self):
        self.assertEqual(self.decision(self.base, self.base),
                         "images=false\nreason=safe-docs-only\n")

    def test_invalid_or_missing_refs_fail_closed(self):
        for base, head in (("missing-base", self.base), (self.base, "missing-head"),
                           ("", self.base), (self.base, ""), ("--stat", self.base)):
            with self.subTest(base=base, head=head):
                self.assertEqual(self.decision(base, head),
                                 "images=true\nreason=diff-failed\n")

    def test_non_repository_diff_fails_closed(self):
        self.repo = self.repo.parent
        self.assertEqual(self.decision(self.base, self.base),
                         "images=true\nreason=diff-failed\n")

    def test_every_non_pr_event_builds_without_valid_refs(self):
        for event in ("push", "workflow_dispatch", "schedule", "pull_request_target",
                      "release", "unknown", ""):
            with self.subTest(event=event):
                result = self.run_cli("--event", event, "--base", "missing", "--head", "missing")
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(result.stdout,
                                 "images=true\nreason=event-always-builds\ndocs_only=false\n"
                                 "go=true\nscripts=true\npi=true\ninfra=true\ntools=false\n")

    def test_usage_error_cannot_report_a_safe_skip(self):
        result = self.run_cli("--unexpected-option")
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("images=false", result.stdout)

    def test_tui_files_and_safe_docs_skip_images(self):
        for name in ("internal/chat/view.go", "internal/chat/view_test.go",
                     "internal/chat/testdata/terminal.txt", "internal/chat/README.md",
                     "internal/chat/space name.go", "docs/operator-chat.md"):
            with self.subTest(path=name):
                self.write(name)
                self.assertEqual(self.decision(self.base, self.commit()),
                                 "images=false\nreason=safe-chat-only\n")

    def test_tui_exception_does_not_hide_other_changes(self):
        self.write("internal/chat/view.go")
        chat = self.commit()
        for name in ("internal/protocol/types.go", "internal/hub/server.go",
                     "internal/peer/transport.go", "cmd/operator/main.go",
                     "infra/image/install.sh", "scripts/ci-incus.sh",
                     ".github/workflows/ci.yml", "go.mod", "go.sum",
                     "internal/chatty/view.go", "internal/chat.go",
                     "docs/nested/guide.md"):
            with self.subTest(path=name):
                self.git("reset", "--hard", chat)
                self.write(name)
                self.assert_builds(self.base, self.commit())

    def test_case_lookalike_is_not_the_tui_directory(self):
        # No lowercase chat directory in this fixture: on macOS it would
        # absorb this write and Git would correctly report the lowercase path.
        self.write("internal/Chat/view.go")
        head = self.commit()
        self.assertIn("internal/Chat/view.go", self.git("ls-tree", "-r", "--name-only", head))
        self.assert_builds(self.base, head)

    def test_tui_deletion_is_classified_by_deleted_path(self):
        self.write("internal/chat/view.go")
        before = self.commit()
        (self.repo / "internal/chat/view.go").unlink()
        self.assertEqual(self.decision(before, self.commit()),
                         "images=false\nreason=safe-chat-only\n")

    def test_rename_across_tui_boundary_builds_in_both_directions(self):
        self.write("internal/chat/view.go")
        before = self.commit()
        (self.repo / "internal/protocol").mkdir()
        (self.repo / "internal/chat/view.go").rename(self.repo / "internal/protocol/view.go")
        after = self.commit()
        self.assert_builds(before, after)
        self.assert_builds(after, before)

    def test_rename_within_tui_can_skip(self):
        self.write("internal/chat/before.go")
        before = self.commit()
        (self.repo / "internal/chat/before.go").rename(self.repo / "internal/chat/after.go")
        self.assertEqual(self.decision(before, self.commit()),
                         "images=false\nreason=safe-chat-only\n")

    def test_earlier_system_change_is_not_hidden_by_latest_tui_commit(self):
        self.write("internal/protocol/types.go")
        self.commit()
        self.write("internal/chat/view.go")
        self.assert_builds(self.base, self.commit())

    def test_force_full_overrides_each_pr_skip(self):
        heads = [self.base]
        for name in ("README.md", "internal/chat/view.go"):
            self.write(name)
            heads.append(self.commit())
        for head in heads:
            with self.subTest(head=head):
                result = self.run_cli("--event", "pull_request", "--base", self.base,
                                      "--head", head, "--force-full")
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(result.stdout,
                                 "images=true\nreason=forced-full\ndocs_only=false\n"
                                 "go=true\nscripts=true\npi=true\ninfra=true\ntools=false\n")

    def test_force_full_preserves_non_pr_event_policy(self):
        for event in ("push", "workflow_dispatch", "schedule", "unknown"):
            with self.subTest(event=event):
                result = self.run_cli("--event", event, "--force-full")
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(result.stdout,
                                 "images=true\nreason=event-always-builds\ndocs_only=false\n"
                                 "go=true\nscripts=true\npi=true\ninfra=true\ntools=false\n")
