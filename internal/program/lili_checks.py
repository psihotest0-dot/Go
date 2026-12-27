"""Runs test_main.py as "python -m unittest -v test_main" does, and writes under a check that did not pass what
the program printed in it: a model mends what it sees, and its checks often say only "1 != 0" (P194).

A program with a window (tkinter) gets a screen nobody sees, a check that its window opens, and an error for
what nobody would see: a button that breaks, or a dialog that waits for a click.

The program meets here what it would on Windows (lili_windows.py), unless it asks itself which system it is on."""
import glob
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
import unittest

LAST, SHOWN = 2, 600
CHECKS = os.path.abspath(__file__)
WINDOWS = os.path.join(os.path.dirname(CHECKS), "lili_windows.py")
MAIN = os.path.join(os.path.dirname(CHECKS), "main.py")
OPEN = 8  # seconds the window of the program has to show itself
EMPTY, CLOSED = 33, 34  # how look() ends
ran = []
broke = []  # what broke in the buttons of the window during a check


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


def uses_window(names):
    texts = (open(n, encoding="utf-8", errors="replace").read() for n in names)
    return any(re.search(r"^\s*(?:import|from)\s+tkinter\b", t, re.M) for t in texts)


def lines(names):
    for n in names:
        with open(n, encoding="utf-8", errors="replace") as f:
            yield from f


def has_own_way(names):
    """The program asks which system it is on: here it would take the way that is not for Windows, and be blamed for it.
    Clearing the screen ("cls" or "clear") is no such way."""
    return any(re.search(r"\bos\.name\b|\bsys\.platform\b|\bplatform\.(?:system|platform|uname)\b", x) and not re.search(r"\b(?:cls|clear)\b", x) for x in lines(names))


def like_windows():
    folder = tempfile.mkdtemp()
    shutil.copy(WINDOWS, os.path.join(folder, "sitecustomize.py"))
    os.environ["PYTHONPATH"] = folder  # for what the checks start
    import lili_windows  # noqa: F401  for what they call here


def open_screen():
    os.makedirs("/tmp/.X11-unix", exist_ok=True)
    os.chmod("/tmp/.X11-unix", 0o1777)
    screen = subprocess.Popen(["Xvfb", ":99", "-screen", "0", "1280x800x24", "-nolisten", "tcp"], stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    os.environ["DISPLAY"] = ":99"
    until = time.monotonic() + 5
    while not os.path.exists("/tmp/.X11-unix/X99") and time.monotonic() < until:
        time.sleep(0.02)
    return screen


def watch_window():
    import tkinter
    from tkinter import commondialog

    def waits(self, *args, **kwargs):
        raise RuntimeError(f"тук програмата отваря прозорче ({type(self).__name__}) и чака човек да натисне нещо; в проверка го замени с unittest.mock.patch, а съобщенията пиши в самия прозорец")

    commondialog.Dialog.show = waits
    tkinter.Misc.wait_window = waits
    tkinter.Tk.report_callback_exception = lambda self, *err: broke.append(err)


def look():
    """Runs main.py as the person does and, when its window is there, ends with EMPTY if nothing is in it."""
    import runpy
    import tkinter

    def inside(widget):
        for child in widget.winfo_children():
            if child.winfo_ismapped() and not isinstance(child, tkinter.Toplevel):
                yield child
            yield from inside(child)

    def mainloop(root=None, n=0):
        root = root or tkinter._default_root
        until = time.monotonic() + 1
        while time.monotonic() < until:
            root.update()
            time.sleep(0.02)
        sys.stderr.flush()
        os._exit(0 if any(inside(root)) else EMPTY)

    tkinter.Misc.mainloop = mainloop
    tkinter.mainloop = lambda n=0: mainloop()
    sys.argv = [MAIN]
    runpy.run_path(MAIN, run_name="__main__")
    os._exit(CLOSED)


class Window(unittest.TestCase):
    def test_window_opens(self):
        with tempfile.TemporaryDirectory() as folder:
            process = subprocess.Popen([sys.executable, CHECKS, "look"], cwd=folder, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            try:
                _, err = plain(process, timeout=OPEN)
            except subprocess.TimeoutExpired:
                return  # it goes on with a loop of its own
            finally:
                process.kill()
        if process.returncode == EMPTY:
            self.fail("python main.py отваря празен прозорец, без нито едно поле и бутон: пуснат така, main.py не прави това, което правят проверките")
        if process.returncode:
            self.fail("python main.py без аргументи трябва да отвори прозореца и да го държи отворен, а " + ("свърши веднага" if process.returncode == CLOSED else "не тръгна: " + tail(err)))


class Loader(unittest.TestLoader):
    window = False

    def loadTestsFromNames(self, names, module=None):
        suite = super().loadTestsFromNames(names, module)
        if self.window:
            suite.addTest(Window("test_window_opens"))
        return suite


class Result(unittest.TextTestResult):
    def startTest(self, test):
        ran.clear()
        broke.clear()
        super().startTest(test)

    def addSuccess(self, test):
        if broke:  # the check has not seen it, and the person would see a button that does nothing
            return self.addError(test, broke[0])
        super().addSuccess(test)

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
    if sys.argv[1:] == ["look"]:
        look()
    loader, screen = Loader(), None
    sources = [n for n in glob.glob("*.py") if n not in (os.path.basename(CHECKS), os.path.basename(WINDOWS))]
    program_files = [n for n in sources if n != "test_main.py"]
    if not has_own_way(program_files):
        like_windows()
    if uses_window(sources):
        screen = open_screen()
        watch_window()
        loader.window = uses_window(program_files)
    program = unittest.main(module=None, exit=False, argv=["python -m unittest", "-v", "test_main"], testLoader=loader, testRunner=unittest.TextTestRunner(verbosity=2, resultclass=Result))
    if screen:
        screen.kill()
    if not program.result.wasSuccessful() and any("ZoneInfo" in x for x in lines(program_files)):
        print("Бележка: ZoneInfo не намира нито една часова зона на Windows, където ще върви програмата, затова не ги намира и тук. Смятай отместванията и лятното време в кода.", file=sys.stderr)
    sys.exit(not program.result.wasSuccessful())
