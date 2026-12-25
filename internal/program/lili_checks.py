"""Runs test_main.py as "python -m unittest -v test_main" does, and writes under a check that did not pass what
the program printed in it: a model mends what it sees, and its checks often say only "1 != 0" (P194)."""
import os
import subprocess
import sys
import unittest

LAST, SHOWN = 2, 600
ran = []


def tail(text):
    if isinstance(text, bytes):
        text = text.decode("utf-8", "replace")
    text = (text or "").strip()
    return text if len(text) <= SHOWN else "…" + text[-SHOWN:]


def note(process, how, out, err):
    args = [process.args] if isinstance(process.args, (str, bytes)) else [os.fsdecode(a) for a in process.args]
    args = ["python" if a == sys.executable else os.path.basename(a) if str(a).endswith(".py") else str(a) for a in args]
    ran.append("\n".join(["$ " + " ".join(args)[:300] + "  -> " + how] + [x for x in (tail(out), tail(err)) if x]))


def communicate(self, *args, **kwargs):
    try:
        out, err = plain(self, *args, **kwargs)
    except subprocess.TimeoutExpired as e:
        note(self, "не свърши навреме", e.output, e.stderr)
        raise
    note(self, f"код {self.returncode}", out, err)
    return out, err


plain, subprocess.Popen.communicate = subprocess.Popen.communicate, communicate


class Result(unittest.TextTestResult):
    def startTest(self, test):
        ran.clear()
        super().startTest(test)

    def addFailure(self, test, err):
        super().addFailure(test, err)
        self.show(self.failures)

    def addError(self, test, err):
        super().addError(test, err)
        self.show(self.errors)

    def addSubTest(self, test, subtest, err):
        was = len(self.failures)
        super().addSubTest(test, subtest, err)
        if err is not None:
            self.show(self.failures if len(self.failures) > was else self.errors)

    def show(self, rows):
        # Indented: nothing the program printed is taken for a line of the checks.
        if ran:
            text = "\n".join(ran[-LAST:]).replace("\n", "\n    ")
            rows[-1] = (rows[-1][0], rows[-1][1] + "\nКакво изписа програмата в тази проверка:\n    " + text + "\n")


if __name__ == "__main__":
    unittest.main(module=None, argv=["python -m unittest", "-v", "test_main"], testRunner=unittest.TextTestRunner(verbosity=2, resultclass=Result))
