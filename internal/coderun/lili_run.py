"""Runs the code a person attached to the conversation, in the closed place, and says what happened (package
coderun). lili_run.json says what to do: main (the file), runs (args and typed of each), calls, window, seconds.
The last line it prints is the report.

Every run has a folder of its own with the person's files alone, so nothing a run wrote is there for the next."""
import ast
import builtins
import contextlib
import importlib.machinery
import importlib.util
import io
import json
import os
import re
import shlex
import shutil
import signal
import subprocess
import sys
import threading
import time
import traceback

WORK, OWN = "/work", "/tmp/lili"
KEPT = 1500  # characters of the beginning, and of the end, of an output
ROOM = 8000  # bytes of the report: it goes next to the message, and the talk needs its room
MOST_BUTTONS = 24
MARK = "LILI-RUN "
RUN_FOLDER = re.compile(r"/work/run-\d+/")

# What the person would type is shown as on their screen, after the question of the program.
ECHO = '''import builtins
_read = builtins.input
def input(prompt="", /):
    text = _read(prompt)
    print(text, flush=True)
    return text
builtins.input = input
'''
OUR_FRAMES = re.compile(r'  File "(?:/tmp/lili/[^"]*|<string>|<frozen runpy>)".*\n(?:    .*\n)*')


def theirs(text):
    """The text as it would be in the person's folder."""
    return RUN_FOLDER.sub("", text).replace("lili_try.", "")


class Kept:
    """The beginning and the end of what a program prints: it may print without end."""

    def __init__(self, pipe):
        self.head, self.tail, self.size, self.pipe = b"", b"", 0, pipe
        self.thread = threading.Thread(target=self.read, daemon=True)
        self.thread.start()

    def read(self):
        while piece := self.pipe.read1(65536):
            self.size += len(piece)
            if len(self.head) < 4 * KEPT:
                self.head += piece[: 4 * KEPT]
            self.tail = (self.tail + piece)[-4 * KEPT :]

    def text(self):
        self.thread.join(2)
        if self.size <= 4 * KEPT:
            return self.tail.decode("utf-8", "replace")
        return self.head[: 4 * KEPT].decode("utf-8", "replace") + "\n…\n" + self.tail.decode("utf-8", "replace")


def shorter(text, kept):
    text = text.strip("\n")
    return text if len(text) <= 2 * kept else text[:kept] + "\n…\n" + text[-kept:]


def broken(names):
    """The files Python cannot read."""
    found = []
    for name in names:
        try:
            with open(os.path.join(WORK, name), "rb") as f:
                compile(f.read(), name, "exec", dont_inherit=True)
        except SyntaxError as e:
            found.append({"file": name, "line": e.lineno or 0, "error": f"{type(e).__name__}: {e.msg}", "source": (e.text or "").strip()[:200]})
        except ValueError as e:
            found.append({"file": name, "line": 0, "error": f"{type(e).__name__}: {e}", "source": ""})
    return found


def missing(names):
    """The libraries the files import that are neither here nor among the files."""
    own, wanted = {os.path.splitext(n)[0] for n in names}, set()
    for name in names:
        with open(os.path.join(WORK, name), "rb") as f:
            tree = ast.parse(f.read())
        for node in ast.walk(tree):
            if isinstance(node, ast.Import):
                wanted.update(a.name.split(".")[0] for a in node.names)
            elif isinstance(node, ast.ImportFrom) and not node.level and node.module:
                wanted.add(node.module.split(".")[0])
    return sorted(n for n in wanted - own if importlib.util.find_spec(n) is None)


def place(err, names):
    """The last line of the person's files in a traceback, and the error itself."""
    at, error = None, ""
    for m in re.finditer(r'File "([^"]+)", line (\d+)', err):
        if m[1] in names:
            at = {"file": m[1], "line": int(m[2])}
    if "Traceback (most recent call last):" in err:
        for line in err.rsplit("Traceback (most recent call last):", 1)[1].splitlines():
            if line and not line[0].isspace():
                error = line
                break
    return at or {"file": "", "line": 0}, error[:400]


def start(command, names, n, typed="", seconds=10):
    folder = os.path.join(WORK, f"run-{n}")
    os.mkdir(folder)
    for name in names:
        shutil.copy(os.path.join(WORK, name), folder)
    env = dict(os.environ, PYTHONPATH=OWN, PYTHONUNBUFFERED="1", PYTHONIOENCODING="utf-8", HOME=OWN, TMPDIR=OWN)
    process = subprocess.Popen(command(folder), cwd=folder, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, start_new_session=True)
    out, err, late = Kept(process.stdout), Kept(process.stderr), False
    with contextlib.suppress(OSError):
        process.stdin.write(typed.encode())
        process.stdin.close()
    try:
        process.wait(seconds)
    except subprocess.TimeoutExpired:
        late = True
    with contextlib.suppress(OSError):
        os.killpg(process.pid, signal.SIGKILL)  # and what it started
    process.wait()
    errors = theirs(OUR_FRAMES.sub("", err.text()))
    at, error = place(errors, names)
    # What a stopped program was doing is no error of its own.
    run = {"code": 0 if late else process.returncode, "late": late, "out": theirs(out.text()), "err": errors, "error": "" if late else error, **at}
    run["wrote"] = sorted(n for n in os.listdir(folder) if n not in names and n != "__pycache__")[:5]
    shutil.rmtree(folder, ignore_errors=True)
    return run


def words(line):
    try:
        return shlex.split(line)
    except ValueError:
        return line.split()


def named(tree, names):
    """Stack(); s.push(1): the examples forget to give the first thing the name the next steps use."""
    first = tree.body[0] if len(tree.body) > 1 else None
    loose = {n.id for n in ast.walk(tree) if isinstance(n, ast.Name) and n.id not in names and not hasattr(builtins, n.id)}
    if isinstance(first, ast.Expr) and len(loose) == 1:
        tree.body[0] = ast.copy_location(ast.Assign(targets=[ast.Name(loose.pop(), ast.Store())], value=first.value), first)
    return ast.fix_missing_locations(tree)


def seen(value):
    """A value as text; of an object that does not say what it holds, what it holds."""
    if type(value).__repr__ is object.__repr__ and hasattr(value, "__dict__"):
        return f"{type(value).__name__} with {vars(value)!r}"
    return repr(value)


def last_step(node, names):
    """The value of the last step; of a method that gives nothing back, what its object holds after it."""
    call = node.value
    if not isinstance(call, ast.Call) or not isinstance(call.func, ast.Attribute):
        return seen(eval(compile(ast.Expression(call), "<call>", "eval"), names))
    names["_it"] = eval(compile(ast.Expression(call.func.value), "<call>", "eval"), names)
    call.func.value = ast.copy_location(ast.Name("_it", ast.Load()), call)
    value = eval(compile(ast.Expression(call), "<call>", "eval"), names)
    if value is None and hasattr(names["_it"], "__dict__") and not isinstance(names["_it"], type(ast)):
        return "None, and left " + seen(names["_it"])
    return seen(value)


def call_all():
    """In a process of its own: loads the file and makes the calls, each over the names as they were."""
    path, calls, answers = sys.argv[2], json.loads(sys.argv[3]), sys.argv[4]
    folder = os.path.dirname(path)
    sys.path.insert(0, folder)
    loader = importlib.machinery.SourceFileLoader("lili_try", path)
    module = importlib.util.module_from_spec(importlib.util.spec_from_loader("lili_try", loader))
    sys.modules["lili_try"] = module
    loader.exec_module(module)
    for text in calls:
        answer, printed = {"call": text, "out": "", "value": "", "error": "", "file": "", "line": 0}, io.StringIO()
        try:
            with contextlib.redirect_stdout(printed):
                names = dict(vars(module))
                tree = named(ast.parse(text), names)
                last = tree.body.pop() if tree.body and isinstance(tree.body[-1], ast.Expr) else None
                exec(compile(tree, "<call>", "exec"), names)
                if last is not None:
                    answer["value"] = theirs(last_step(last, names))[:300]
        except BaseException as e:
            answer["error"] = theirs("".join(traceback.format_exception_only(e)).strip())[:300]
            answer.update(place_of(e, folder))
        answer["out"] = printed.getvalue()[:300]
        with open(answers, "a", encoding="utf-8") as f:
            f.write(json.dumps(answer) + "\n")


def place_of(e, folder):
    """The last line of the person's files an error went through."""
    at = {"file": "", "line": 0}
    for frame in traceback.extract_tb(e.__traceback__):
        if os.path.dirname(frame.filename) == folder:
            at = {"file": os.path.basename(frame.filename), "line": frame.lineno or 0}
    return at


def press_all():
    """In a process of its own: opens the window as the person does, writes 5 in its empty fields and presses its
    buttons one after another. What a button breaks nobody sees: its error goes where the program was started."""
    import runpy
    import tkinter
    from tkinter import commondialog

    import lili_checks as looks

    path, answers = sys.argv[2], sys.argv[3]
    folder, broke, said, ended = os.path.dirname(path), [], [], []

    def keep(answer):
        with open(answers, "a", encoding="utf-8") as f:
            f.write(json.dumps(answer) + "\n")

    def everything(widget):
        for child in widget.winfo_children():
            yield child
            yield from everything(child)

    def settle(root, seconds):
        until = time.monotonic() + seconds
        while time.monotonic() < until:
            root.update()
            time.sleep(0.02)

    def answered(self, *args, **kwargs):
        said.append(str(self.options.get("message") or self.options.get("title") or "")[:200])
        return ""

    def no_wait(self, window=None):
        said.append("a small window that asks for something")
        (window or self).destroy()

    def mainloop(root=None, n=0):
        root = root or tkinter._default_root
        settle(root, 0.7)
        shown = [w for w in everything(root) if w.winfo_ismapped() and not isinstance(w, tkinter.Toplevel)]
        if not shown:
            os._exit(looks.EMPTY)
        keep({"open": True})
        commondialog.Dialog.show, tkinter.Misc.wait_window = answered, no_wait
        tkinter.Tk.report_callback_exception = lambda self, kind, e, tb: broke.append(e)
        for button in [w for w in shown if w.winfo_class() in ("Button", "TButton")][:MOST_BUTTONS]:
            try:
                text = str(button.cget("text"))
            except tkinter.TclError:
                continue  # the window is gone, or this button
            broke.clear()
            said.clear()
            try:
                for field in shown:
                    if field.winfo_class() in ("Entry", "TEntry", "Spinbox") and not field.get():
                        field.insert(0, "5")
                keep({"button": text})  # one that never ends is known by it
                button.invoke()
                settle(root, 0.15)
            except tkinter.TclError:
                pass  # it closed the window
            answer = {"button": text, "done": True, "said": "; ".join(said), "error": "", "file": "", "line": 0}
            if broke:
                answer.update(place_of(broke[0], folder), error=theirs("".join(traceback.format_exception_only(broke[0])).strip())[:300])
            keep(answer)
            if ended:
                break
        sys.stderr.flush()
        os._exit(0)

    call = tkinter.CallWrapper.__call__

    def called(self, *args):
        try:
            return call(self, *args)
        except SystemExit:  # Tk would tell it from no error of its own
            ended.append(True)

    tkinter.CallWrapper.__call__ = called
    tkinter.Misc.mainloop = mainloop
    tkinter.mainloop = lambda n=0: mainloop()
    sys.path[0] = folder
    sys.argv = [path]
    runpy.run_path(path, run_name="__main__")
    os._exit(looks.CLOSED)


def main():
    os.makedirs(OWN, exist_ok=True)
    with open(os.path.join(WORK, "lili_run.json"), encoding="utf-8") as f:
        spec = json.load(f)
    # What is Lili's own goes away: a program that lists its folder sees the person's files alone.
    for name in ("lili_run.py", "lili_run.json", "lili_checks.py"):
        if os.path.exists(os.path.join(WORK, name)):
            shutil.move(os.path.join(WORK, name), os.path.join(OWN, name))
    with open(os.path.join(OWN, "sitecustomize.py"), "w", encoding="utf-8") as f:
        f.write(ECHO)
    names = [e.name for e in os.scandir(WORK) if e.is_file()]
    python = [n for n in names if n.endswith((".py", ".pyw"))]
    report = {"broken": broken(python), "missing": [], "runs": [], "calls": [], "stuck": ""}
    main_file = spec["main"]
    if not any(b["file"] == main_file for b in report["broken"]):
        report["missing"] = missing([n for n in python if not any(b["file"] == n for b in report["broken"])])
        n = 0
        if spec["window"]:
            sys.path.insert(0, OWN)
            import lili_checks

            lili_checks.open_screen()
            pressed = os.path.join(OWN, "pressed")
            run = start(lambda folder: [sys.executable, os.path.join(OWN, "lili_run.py"), "press", os.path.join(folder, main_file), pressed], names, n, seconds=spec["seconds"])
            run["window"] = {lili_checks.EMPTY: "empty", lili_checks.CLOSED: "closed"}.get(run["code"], "")
            if os.path.exists(pressed):
                run["window"], run["buttons"] = "open", []
                with open(pressed, encoding="utf-8") as f:
                    for row in map(json.loads, f):
                        if run["buttons"] and row.get("done"):
                            run["buttons"][-1] = row
                        elif "button" in row:
                            run["buttons"].append(row)
            if run["window"]:
                run.update(code=0, late=False, error="")
            report["runs"].append(run)
        else:
            for one in spec["runs"]:
                n += 1
                args = words(one["args"])
                run = start(lambda folder: [sys.executable, os.path.join(folder, main_file), *args], names, n, one["typed"], spec["seconds"])
                report["runs"].append({"args": one["args"], "typed": one["typed"], **run})
        if spec["calls"]:
            answers = os.path.join(OWN, "answers")
            run = start(lambda folder: [sys.executable, os.path.join(OWN, "lili_run.py"), "call", os.path.join(folder, main_file), json.dumps(spec["calls"]), answers], names, n + 1, seconds=spec["seconds"])
            if os.path.exists(answers):
                with open(answers, encoding="utf-8") as f:
                    report["calls"] = [json.loads(line) for line in f]
            if run["late"] and len(report["calls"]) < len(spec["calls"]):
                report["stuck"] = spec["calls"][len(report["calls"])]
    kept = KEPT
    while True:
        short = dict(report, runs=[dict(r, out=shorter(r["out"], kept), err=shorter(r["err"], kept)) for r in report["runs"]])
        text = json.dumps(short, ensure_ascii=False)
        if len(text.encode("utf-8", "replace")) <= ROOM or kept < 50:
            break
        kept //= 2
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    print("\n" + MARK + text)


if __name__ == "__main__":
    if sys.argv[1:2] == ["call"]:
        call_all()
    elif sys.argv[1:2] == ["press"]:
        press_all()
    else:
        main()
