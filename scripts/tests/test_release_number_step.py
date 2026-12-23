"""Run the workflow's own allocation step: its Bash must parse and hand the
number on through GITHUB_OUTPUT, for a number, a stale commit and a failed
lookup. The step is read from ci.yml as written, without a YAML library."""

import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]

STAND_IN = (
    "import os, sys\n"
    "assert sys.argv[1:] == ['allocate']\n"
    "if os.environ['RESULT']:\n"
    "    print(os.environ['RESULT'])\n"
    "sys.exit(int(os.environ['EXIT_CODE']))\n"
)


def allocate_step():
    """The run block of the step with id allocate, dedented."""
    lines = (ROOT / ".github/workflows/ci.yml").read_text().splitlines()
    start = next(i for i, line in enumerate(lines) if line.strip() == "- id: allocate")
    indent = len(lines[start]) - len(lines[start].lstrip())
    run = next(i for i in range(start + 1, len(lines)) if lines[i].strip() == "run: |")
    body = []
    for line in lines[run + 1:]:
        if line.strip() and len(line) - len(line.lstrip()) <= indent + 2:
            break
        body.append(line)
    depth = min(len(line) - len(line.lstrip()) for line in body if line.strip())
    return "\n".join(line[depth:] for line in body).strip() + "\n"


class AllocateStepTests(unittest.TestCase):
    def setUp(self):
        self.script = allocate_step()

    def test_the_step_parses(self):
        syntax = subprocess.run(["bash", "-n"], input=self.script, text=True, capture_output=True)
        self.assertEqual(syntax.returncode, 0, syntax.stderr)

    def test_the_step_hands_on_what_allocate_prints(self):
        for number, code, expected in (("1826", 0, "n=1826\n"), ("", 0, "n=\n"), ("1826", 7, "")):
            with self.subTest(number=number, code=code):
                run, output = self.run_step(number, code)
                self.assertEqual(run.returncode, code, run.stderr)
                self.assertEqual(output, expected)
                if code == 0:
                    self.assertIn("release number: " + (number or "none"), run.stdout)

    def run_step(self, number, code):
        with tempfile.TemporaryDirectory(prefix="allocate-step-") as temp:
            root = Path(temp)
            (root / "scripts").mkdir()
            (root / "scripts" / "release_number.py").write_text(STAND_IN)
            output = root / "output"
            output.touch()
            env = dict(os.environ, GITHUB_OUTPUT=str(output), RESULT=number, EXIT_CODE=str(code))
            # Actions runs a run block as bash -e.
            run = subprocess.run(["bash", "-e", "-c", self.script], cwd=root, env=env, text=True, capture_output=True)
            return run, output.read_text()


if __name__ == "__main__":
    unittest.main()
