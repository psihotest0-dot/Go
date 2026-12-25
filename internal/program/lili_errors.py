"""Lili's file: it keeps the last error of the program in "последна грешка.txt", so that nobody has to copy it.

"Пусни" switches it on for the window it opens. The program works the same without it.
"""
import sys


def _watch():
    import os
    import re
    import time

    folder = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    if os.path.normcase(os.path.abspath(sys.argv[0])) != os.path.normcase(os.path.join(folder, "main.py")):
        return  # another program, started in the same window
    command = " ".join(["python", "main.py"] + ['"%s"' % a if " " in a or not a else a for a in sys.argv[1:]])
    colors = re.compile(r"\x1b\[[0-9;]*m")
    error = re.compile(r'^(?:Traceback \(most recent call last\):\n)?[ ]+File ".*\n(?:[ ].*\n)*([A-Za-z_][\w.]*)(?::.*)?\n', re.M)
    chain = ("During handling of the above exception", "The above exception was the direct cause")

    def keep(text):
        if len(text) > 12000:
            text = text[:4000] + "\n...\n" + text[-8000:]
        with open(os.path.join(folder, "последна грешка.txt"), "w", encoding="utf-8") as f:
            f.write("Това го записва „Пусни“, за да види Лили какво се е счупило. Може да го изтриеш.\n")
            f.write("Кога: %s\nКоманда: %s\n\n%s" % (time.strftime("%Y-%m-%d %H:%M:%S"), command, text))

    class Errors:
        """The errors of the program on their way to the screen."""

        def __init__(self, out):
            self.out, self.new, self.kept = out, "", ""

        def __getattr__(self, name):
            return getattr(self.out, name)

        def write(self, text):
            done = self.out.write(text)
            try:
                self.look(text)
            except Exception:
                pass
            return done

        def look(self, text):
            self.new = (self.new + colors.sub("", text))[-20000:]
            if not self.new.endswith("\n"):
                return
            found = None
            for found in error.finditer(self.new):
                pass
            if found is None:
                return
            new, self.new = self.new, ""
            if found.group(1).endswith("KeyboardInterrupt"):
                self.kept = ""
                return
            before = new[:found.start()].strip()
            self.kept = self.kept + new if self.kept and before.startswith(chain) else new[found.start():]
            keep(self.kept)

    sys.stderr = Errors(sys.stderr)


try:
    if sys.stderr is not None:
        _watch()
except Exception:
    pass
