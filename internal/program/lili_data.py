"""Starts a program that was changed, and the program as it was, over a copy of what the person keeps in it, and says
how the two ended (package program, trial.go). Of the data nothing is printed: how many of the values the old version
shows are missing in the new one, and of an error its kind, its place, and what of its words is in the code.

lili_data.json says what to do: starts (args and typed of each), windows (the versions that open one),
seconds. old/ and new/ are the two versions, data/ is the copy. The last line it prints is the report."""
import contextlib
import html
import json
import os
import re
import shlex
import shutil
import signal
import sqlite3
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request

WORK, OWN = "/work", "/tmp/lili"
MARK = "LILI-DATA "
KEPT = 2 << 20  # bytes of an output that are looked at
VALUE = re.compile(r"\d+(?:[.,]\d+)?|[^\W\d_]{3,}")
TRACE = "Traceback (most recent call last):"
FRAME = re.compile(r'  File "([^"]+)", line (\d+), in (\S+)\n(?:    (.*)\n)?')
QUOTED = re.compile(r"'([^'\n]{1,60})'|\"([^\"\n]{1,60})\"")
KINDS = {"int", "float", "str", "NoneType", "list", "dict", "tuple", "bytes", "bool", "set"}
SCHEMA = re.compile(r"(?:no such (?:table|column): [\w.]+|table \w+ has no column named \w+|duplicate column name: \w+)$")


def values(text):
    """The words and the amounts of a text; a single digit is everywhere and says nothing."""
    found = set()
    for m in VALUE.findall(text):
        if not m[0].isdigit():
            found.add(m.lower())
        elif len(m) > 1:
            found.add(float(m.replace(",", ".")))
    return found


def text_of(path):
    """What a file of the person says, and whether all of it was read so."""
    with open(path, "rb") as f:
        raw = f.read()
    if raw.startswith(b"SQLite format 3"):
        try:
            with contextlib.closing(sqlite3.connect(path)) as db:
                tables = [r[0] for r in db.execute("select name from sqlite_master where type = 'table'")]
                rows = (row for t in tables for row in db.execute('select * from "' + t.replace('"', '""') + '"'))
                return "\n".join(" ".join(map(str, row)) for row in rows), True
        except sqlite3.Error:
            return "", False
    try:
        text = raw.decode("utf-8-sig")
    except UnicodeDecodeError:
        return raw.decode("cp1251", "ignore"), False
    with contextlib.suppress(ValueError, RecursionError):
        return json.dumps(json.loads(text), ensure_ascii=False), True  # "\u043c" is a letter too
    return text, True


def stored(folder, without=()):
    """The values in the files of a folder: all, and those of the files that were read whole."""
    every, sure = set(), set()
    for at, _, names in os.walk(folder):
        for name in names:
            path = os.path.join(at, name)
            if os.path.relpath(path, folder) in without:
                continue
            text, whole = text_of(path)
            found = values(text)
            every |= found
            if whole:
                sure |= found
    return every, sure


def put(source, folder):
    """Puts the copy of the data in the folder of a version; what the version itself brings stays."""
    for at, _, names in os.walk(source):
        there = os.path.normpath(os.path.join(folder, os.path.relpath(at, source)))
        os.makedirs(there, exist_ok=True)
        for name in names:
            if not os.path.exists(os.path.join(there, name)):
                shutil.copy(os.path.join(at, name), there)


class Kept:
    """The beginning of what a program prints; it may print without end."""

    def __init__(self, pipe):
        self.raw = b""
        self.thread = threading.Thread(target=self.read, args=(pipe,), daemon=True)
        self.thread.start()

    def read(self, pipe):
        while piece := pipe.read1(65536):
            if len(self.raw) < KEPT:
                self.raw += piece

    def text(self):
        self.thread.join(2)
        return self.raw.decode("utf-8", "replace")


def listening():
    """The port a program waits on, 0 for none."""
    for table in ("/proc/net/tcp", "/proc/net/tcp6"):
        with contextlib.suppress(OSError), open(table) as f:
            for row in f.read().splitlines()[1:]:
                field = row.split()
                if field[3] == "0A":
                    return int(field[1].rsplit(":", 1)[1], 16)
    return 0


def page(port):
    """What the first page says, without its tags; good: it came."""
    try:
        with urllib.request.urlopen(f"http://127.0.0.1:{port}/", timeout=3) as answer:
            text, good = answer.read(KEPT).decode("utf-8", "replace"), True
    except urllib.error.HTTPError as e:
        text, good = "", e.code < 500
    except OSError:
        text, good = "", False
    return html.unescape(re.sub(r"(?is)<(script|style)\b.*?</\1>|<[^>]+>", " ", text)), good


def error_of(err, folder, code):
    """The error in what Python wrote: its kind, with the words of it that are in the code, and its last places."""
    last = err.rsplit(TRACE, 1)[1]
    line = next((row for row in last.splitlines() if row and not row[0].isspace()), "")
    kind, _, said = line.partition(":")
    said = said.strip()
    if kind.startswith("sqlite3.") and SCHEMA.match(said):
        kind += ": " + said
    elif words := [w for pair in QUOTED.findall(said) for w in pair if w and (w in KINDS or w in code)]:
        kind += ": " + ", ".join(f"'{w}'" for w in words[:3])
    places = [{"file": os.path.basename(p), "line": int(n), "in": f, "code": c.strip()[:200]} for p, n, f, c in FRAME.findall(last) if os.path.dirname(p) == folder]
    return kind[:200], places[-3:]


def start(command, folder, typed, seconds, code):
    env = dict(os.environ, PYTHONUNBUFFERED="1", PYTHONIOENCODING="utf-8", HOME=OWN, TMPDIR=OWN)
    process = subprocess.Popen(command, cwd=folder, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, start_new_session=True)
    out, err, seen, how = Kept(process.stdout), Kept(process.stderr), "", ""
    with contextlib.suppress(OSError):
        process.stdin.write(typed.encode())
        process.stdin.close()
    until = time.monotonic() + seconds
    while process.poll() is None and not how:
        if port := listening():
            seen, good = page(port)
            how = "ok" if good else "page"
            time.sleep(0.2)  # what broke is written after the answer
        elif time.monotonic() > until:
            how = "late"
        time.sleep(0.05)
    with contextlib.suppress(OSError):
        os.killpg(process.pid, signal.SIGKILL)  # and what it started
    process.wait()
    errors = err.text()
    how = how or ("ok" if process.returncode == 0 else "code")
    end = {"how": how, "error": "", "at": []}
    if how in ("code", "page") and TRACE in errors:
        end["error"], end["at"] = error_of(errors, folder, code)
        # It asked for more than was typed: it came that far.
        end["how"] = "ok" if end["error"].startswith("EOFError") else "error"
    return end, out.text() + "\n" + seen


def look(path):
    """In a process of its own: opens the window as the person does and prints what is written in it."""
    import runpy
    import tkinter
    from tkinter import commondialog

    def rows(tree, parent):
        for item in tree.get_children(parent):
            yield " ".join(map(str, [tree.item(item, "text"), *tree.item(item, "values")]))
            yield from rows(tree, item)

    def texts(widget):
        for child in widget.winfo_children():
            with contextlib.suppress(tkinter.TclError):
                kind = child.winfo_class()
                if kind == "Treeview":
                    yield from rows(child, "")
                elif kind == "Listbox":
                    yield from map(str, child.get(0, "end"))
                elif kind == "Text":
                    yield child.get("1.0", "end")
                elif kind in ("Entry", "TEntry", "Spinbox", "TSpinbox", "TCombobox"):
                    yield child.get()
                else:
                    yield str(child.cget("text"))
            yield from texts(child)

    def mainloop(root=None, n=0):
        root = root or tkinter._default_root
        until = time.monotonic() + 0.7
        while time.monotonic() < until:
            root.update()
            time.sleep(0.02)
        print("\n".join(texts(root)), flush=True)
        sys.stderr.flush()
        os._exit(0)

    commondialog.Dialog.show = lambda self, *args, **kwargs: ""
    tkinter.Misc.mainloop = mainloop
    tkinter.mainloop = lambda n=0: mainloop()
    sys.path[0:0] = [os.path.dirname(path)]
    sys.argv = [path]
    runpy.run_path(path, run_name="__main__")


def words(line):
    try:
        return shlex.split(line)
    except ValueError:
        return line.split()


def main():
    with open(os.path.join(WORK, "lili_data.json"), encoding="utf-8") as f:
        spec = json.load(f)
    os.makedirs(OWN, exist_ok=True)
    data = os.path.join(WORK, "data")
    every, sure = stored(data)
    folders, brought, codes = {}, {}, {}
    for version in ("old", "new"):
        folder = folders[version] = os.path.join(WORK, version)
        brought[version] = set(os.listdir(folder))
        codes[version] = ""
        for name in brought[version]:
            if name.endswith(".py") and name != "test_main.py":
                with open(os.path.join(folder, name), encoding="utf-8") as f:
                    codes[version] += f.read() + "\n"
        put(data, folder)
    shutil.rmtree(data)
    # The names of the columns are in the code; what the person has written is not.
    every, sure = every - values(codes["old"]), sure - values(codes["old"])

    screen = None
    if spec["windows"]:
        sys.path.insert(0, WORK)
        import lili_checks

        screen = lili_checks.open_screen()
    report = {"starts": [], "gone": 0}
    for one in spec["starts"]:
        ends, outs = {}, {}
        for version, folder in folders.items():
            path = os.path.join(folder, "main.py")
            command = [sys.executable, path, *words(one["args"])]
            if version in spec["windows"]:
                command = [sys.executable, os.path.join(WORK, "lili_data.py"), "look", path]
            ends[version], outs[version] = start(command, folder, one["typed"], spec["seconds"], codes[version])
        shown = values(outs["old"]) & every
        report["starts"].append({**ends, "shown": len(shown), "lost": len(shown - values(outs["new"]))})
    left = {v: stored(folders[v], brought[v]) for v in folders}
    report["gone"] = len((sure & left["old"][1]) - left["new"][0])
    if screen:
        screen.kill()
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    print("\n" + MARK + json.dumps(report, ensure_ascii=False))


if __name__ == "__main__":
    if sys.argv[1:2] == ["look"]:
        look(sys.argv[2])
    else:
        main()
