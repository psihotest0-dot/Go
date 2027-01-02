"""The exam of Lili (P174, "the looking glass"): the same real messages, asked again after a change.

    py -X utf8 scripts/lili-exam/exam.py refresh                 a new frozen copy of the database
    py -X utf8 scripts/lili-exam/exam.py run --label "..."       the whole exam, compared with the last one
    py -X utf8 scripts/lili-exam/exam.py run --short             the short one
    py -X utf8 scripts/lili-exam/exam.py compare OLD NEW         two snapshots again
    py -X utf8 scripts/lili-exam/exam.py blame                   which part of the request a red light comes from
    py -X utf8 scripts/lili-exam/exam.py try FILE                another text of the prompt, before the code is touched
    py -X utf8 scripts/lili-exam/exam.py case add "her words" --why "..."   a bad answer becomes a question of the exam
    py -X utf8 scripts/lili-exam/exam.py list                    the snapshots
    py -X utf8 scripts/lili-exam/exam.py tics                    what she has begun to repeat in the living chat

It runs the server itself, built from the working copy, next to the live one: on its own database (a
container with a frozen copy), port and folder of files, without Telegram, without a paid model and
with canned answers of the internet. A proxy before the local model writes down every request, so the
whole way of a message is seen: the notes next to it, the road, the tools, the time, the reply.
Talks are replayed with her NEW replies in the history. The live database is only read: by refresh, tics, case and for the new 👎 of a run.

The messages are private: they and the snapshots are in LILI_EXAM_HOME (by default
~/go-monolith-backups/lili-exam), never in the repository. See README.md here.
"""
import argparse
import datetime as dt
import gzip
import hashlib
import http.client
import http.server
import json
import math
import os
import random
import re
import shutil
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
from collections import Counter
from pathlib import Path

import blame
import cases
import tics
import tryout

HERE = Path(__file__).resolve().parent
REPO = HERE.parent.parent
HOME = Path(os.environ.get("LILI_EXAM_HOME") or Path.home() / "go-monolith-backups" / "lili-exam")
CONTAINER, DATABASE, DB_PORT = "lili-exam-db", "lili_exam", 5433
DSN = f"postgres://postgres:exam@127.0.0.1:{DB_PORT}/{DATABASE}?sslmode=disable"
LIVE_CONTAINER = "go-db-1"
SERVER_PORT, PROXY_PORT = 8099, 18305
MODEL = ("127.0.0.1", 13305)
SECRET = re.compile(r"TOKEN|KEY|PASSWORD|SECRET|CHAT_IDS|DATABASE_URL")
# LLM_*_TOKENS are sizes, not secrets.
NOT_SECRET = re.compile(r"^LLM_\w*TOKENS$")


def die(message):
    sys.exit("exam: " + message)


def sh(*args, **kw):
    kw.setdefault("cwd", REPO)
    r = subprocess.run(args, capture_output=True, text=True, encoding="utf-8", errors="replace", **kw)
    if r.returncode:
        die(f"{' '.join(map(str, args[:4]))}... failed:\n{(r.stderr or r.stdout)[-2000:]}")
    return r.stdout


# ---------------------------------------------------------------- the database of the exam


def sql(text):
    return sh("docker", "exec", "-i", CONTAINER, "psql", "-U", "postgres", "-d", DATABASE, "-qAt", "-v", "ON_ERROR_STOP=1", input=text)


def rows(select):
    out = sql(f"SELECT row_to_json(one_row) FROM ({select}) one_row;")
    return [json.loads(line) for line in out.splitlines() if line]


def quote(text):
    return "'" + str(text).replace("'", "''") + "'"


def start_database():
    names = sh("docker", "ps", "-a", "--filter", f"name=^{CONTAINER}$", "--format", "{{.Names}}").split()
    if not names:
        image = sh("docker", "inspect", LIVE_CONTAINER, "--format", "{{.Config.Image}}").strip()
        # Nothing here must survive a crash: it is a copy. The memory is small on purpose - the live
        # database is in the same virtual machine.
        sh("docker", "run", "-d", "--name", CONTAINER, "-p", f"127.0.0.1:{DB_PORT}:5432", "--memory", "1300m", "--shm-size", "600m",
           "-e", "POSTGRES_PASSWORD=exam", "-e", f"POSTGRES_DB={DATABASE}", "-v", "lili_exam_db19:/var/lib/postgresql", image,
           "postgres", "-c", "shared_buffers=256MB", "-c", "maintenance_work_mem=400MB", "-c", "work_mem=32MB",
           "-c", "fsync=off", "-c", "synchronous_commit=off", "-c", "full_page_writes=off", "-c", "max_wal_size=4GB",
           # The search of the books by words (migration 00061) is there only when it is loaded at the start.
           "-c", "shared_preload_libraries=pg_textsearch", "-c", "pg_textsearch.memory_limit=128MB")
    else:
        sh("docker", "start", CONTAINER)
    for _ in range(60):
        r = subprocess.run(["docker", "exec", CONTAINER, "pg_isready", "-h", "127.0.0.1", "-U", "postgres"], capture_output=True)
        if r.returncode == 0:
            return
        time.sleep(1)
    die("the database of the exam did not start")


def stop_database():
    sh("docker", "stop", CONTAINER)


def refresh(_):
    start_database()
    sh("docker", "exec", CONTAINER, "psql", "-U", "postgres", "-d", "postgres", "-qc", f"DROP DATABASE IF EXISTS {DATABASE} WITH (FORCE)")
    sh("docker", "exec", CONTAINER, "psql", "-U", "postgres", "-d", "postgres", "-qc", f"CREATE DATABASE {DATABASE}")
    print("copying the live database (it is only read) ...", flush=True)
    dump = subprocess.Popen(["docker", "exec", LIVE_CONTAINER, "pg_dump", "-U", "postgres", "-Fc", "-Z0", "--no-owner", "--no-privileges",
                             "-d", "postgres"], stdout=subprocess.PIPE)
    load = subprocess.run(["docker", "exec", "-i", CONTAINER, "pg_restore", "-U", "postgres", "-d", DATABASE, "--no-owner", "--no-privileges"],
                          stdin=dump.stdout)
    if dump.wait() or load.returncode:
        die("the copy failed")
    freeze()
    stop_database()


def freeze():
    sql((HERE / "db.sql").read_text(encoding="utf-8"))
    HOME.mkdir(parents=True, exist_ok=True)
    base = {"frozen_at": dt.datetime.now().astimezone().isoformat(timespec="seconds"),
            **rows("SELECT (SELECT count(*) FROM public.messages) AS messages, (SELECT count(*) FROM public.memories) AS memories, "
                   "(SELECT count(*) FROM public.ingested_files) AS files, (SELECT max(version_id) FROM public.goose_db_version) AS schema")[0]}
    (HOME / "base.json").write_text(json.dumps(base, indent=1), encoding="utf-8")
    print("frozen:", base)


# ---------------------------------------------------------------- the proxy before the model, and the internet

CALLS, IN_FLIGHT, LOCK = [], [0], threading.Lock()

WEB = {
    # Results that do not hold what is asked (P179, package Б), and prices of a thing the model does not know of.
    "пергам|pergam": [
        ("Pergamonmuseum – Staatliche Museen zu Berlin", "Das Pergamonmuseum ist seit dem 23. Oktober 2023 wegen Sanierung vollständig geschlossen. Der Nordflügel mit dem Pergamonaltar soll 2027 wieder öffnen."),
        ("Museumsinsel Berlin", "Die Museumsinsel gehört seit 1999 zum UNESCO-Welterbe. Fünf Häuser liegen im Herzen Berlins.")],
    "шампионск|champions": [
        ("UEFA Champions League format", "Since the 2024/25 season 36 teams play in a single league phase. Each team plays eight matches against eight different opponents."),
        ("Champions League – UEFA.com", "Fixtures, results, tables and video highlights from the UEFA Champions League.")],
    "playstation|плейстейшън": [
        ("PlayStation 6 price revealed", "Sony has set the price of the PlayStation 6 at $599.99 in the US and €649 in Europe. Pre-orders open on 5 January at 10 a.m. ET.")],
    "времето|прогноза|weather|температур": [
        ("Времето в Берлин", "Утре: облачно с превалявания, от 2 до 7 градуса, слаб западен вятър."),
        ("Прогноза за седмицата", "До края на седмицата остава облачно, около 5 градуса, възможен сняг в неделя.")],
    "новини|news|свят|light": [
        ("Световни новини", "Лидерите на ЕС се споразумяха за нов бюджет. В Япония отвориха най-дългия подводен тунел."),
        ("Новини от деня", "Цените на петрола се понижиха с 2 процента. Силна буря остави 40 000 домакинства във Франция без ток.")],
    "": [
        ("Обща страница", "Кратък текст по темата: според източника това се прави всяка събота от 20:15 часа."),
        ("Втора страница", "Още подробности: има и повторение в неделя сутрин.")],
}


class Proxy(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.0"

    def log_message(self, *_):
        pass

    def do_GET(self):
        self.forward(b"")

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if self.path.startswith("/web/"):
            return self.web(body)
        self.forward(body)

    def web(self, body):
        text = body.decode("utf-8", "replace").lower()
        found = next(v for k, v in WEB.items() if re.search(k, text))
        # ".invalid" never resolves: a page of these is asked for here too, never on the internet.
        out = {"results": [{"title": t, "url": f"https://exam{i}.invalid/page", "snippet": s, "content": s} for i, (t, s) in enumerate(found)]}
        if "search" not in self.path:
            out = {"title": found[0][0], "content": " ".join(s for _, s in found), "url": "https://exam0.invalid/page"}
        raw = json.dumps(out, ensure_ascii=False).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def forward(self, body):
        call = {"path": self.path, "start": time.time(), "request": None, "response": b""}
        try:
            call["request"] = json.loads(body) if body else None
        except ValueError:
            pass
        with LOCK:
            IN_FLIGHT[0] += 1
            if call["request"] is not None:
                CALLS.append(call)
        try:
            up = http.client.HTTPConnection(*MODEL, timeout=600)
            headers = {k: v for k, v in self.headers.items() if k.lower() not in ("host", "connection", "content-length", "accept-encoding")}
            up.request(self.command, self.path, body or None, headers)
            resp = up.getresponse()
            self.send_response(resp.status)
            self.send_header("Content-Type", resp.getheader("Content-Type") or "application/json")
            self.end_headers()
            while chunk := resp.read1(65536):
                call.setdefault("first", time.time())
                call["response"] += chunk
                self.wfile.write(chunk)
                self.wfile.flush()
            up.close()
        except (OSError, http.client.HTTPException) as err:
            call["error"] = repr(err)
        finally:
            call["end"] = time.time()
            with LOCK:
                IN_FLIGHT[0] -= 1


def wait_quiet(timeout=180):
    """Waits for the work after a reply (a summary, an event of the future), so that it does not slow the next message."""
    quiet, end = 0, time.time() + timeout
    while time.time() < end:
        quiet = quiet + 1 if IN_FLIGHT[0] == 0 else 0
        if quiet == 4:
            return
        time.sleep(0.1)


# The notes next to the message, by how they begin. The order is the order they are looked for in.
NOTES = [
    ("other opening", "your last replies began with "),
    ("books", "below are passages from his own books"), ("book ideas", "below are ideas from his own books"),
    ("gap", "time has passed"), ("now", "it is now "), ("event passed", "something the person told you of earlier has passed"),
    ("raise", "one of his things that you remember"), ("ahead", "picture him a little later"), ("thoughts", "your own private thoughts about him"), ("level", "how close the two of you are now"),
    ("reproach", "he hurt you "), ("nothing removed", "you have no tool that deletes or removes"), ("question", "end this reply with ONE short question"), ("light question", "you may end with ONE short question back"),
    ("light", "this is light talk."), ("statement", "end this reply with a statement"), ("plan of the answer", "telling you something personal"),
    ("archive", "asks about an earlier conversation"), ("agenda", "all that is noted ahead for him"), ("whole file", "the attached file"), ("pictures", "you do not see pictures"),
    ("link left", "the link in this message was NOT opened"), ("numbers", "gave a number that is nowhere in what the tools returned"),
    ("of the file", "his message is about the document he attached to this conversation"), ("just attached", "right before this message he attached"),
]
# The short calls of the local model, by the fields of their schema.
HELPERS = {"plan": "ahead?", "fits": "raise?", "road": "road?", "route": "road?", "books": "books?", "how_to_talk": "tone?", "about": "file?", "parts": "parts?"}


def notes_of(text):
    out = []
    for note in re.findall(r"\[(?:Note|For the assistant|[A-Z][a-z]+ note)[^\[]*", text):
        name = next((n for n, sign in NOTES if sign in note), None)
        out.append(name or "? " + re.sub(r"^\[Note for the \w+(?:, not [^:]*)?: ", "", note)[:60].strip())
    return out


def stream_of(raw):
    """The text and the tools of an answer of the model, streamed or not."""
    text, tools = "", {}
    for line in raw.decode("utf-8", "replace").splitlines():
        if line.startswith("data: "):
            line = line[6:]
        elif not line.startswith("{"):
            continue
        try:
            choice = (json.loads(line).get("choices") or [{}])[0]
        except (ValueError, AttributeError):
            continue
        part = choice.get("delta") or choice.get("message") or {}
        text += part.get("content") or ""
        for i, c in enumerate(part.get("tool_calls") or []):
            t = tools.setdefault(c.get("index", i), {"name": "", "arguments": ""})
            t["name"] += (c.get("function") or {}).get("name") or ""
            t["arguments"] += (c.get("function") or {}).get("arguments") or ""
    return text, list(tools.values())


def given_calls(messages):
    """The calls the code made before the model was asked (given_calls.go): a page or a file the message names."""
    after = max((i for i, m in enumerate(messages) if m["role"] == "user"), default=-1) + 1
    return [{"name": c["function"]["name"], "arguments": c["function"]["arguments"][:300], "by": "code"}
            for m in messages[after:] for c in m.get("tool_calls") or [] if str(c.get("id", "")).startswith("given_")]


def clock_of(text):
    """The day and the hour the model was told: "Monday, 2026-12-21, about 09:00". The hour is under the message (note_hour.go),
    in the prompt before 26.12.2026, or to the minute in the note of a pause: then only the day is here."""
    day = re.search(r"\w+day, \d{4}-\d\d-\d\d(?:, about \d\d:00)?", text)
    hour = re.search(r"\[Time now, not from the user(: about \d\d:00)", text)
    return "" if not day else day[0] + ("," + hour[1][1:] if hour and "about" not in day[0] else "")


def way_of(calls):
    """What the calls of one turn say about its way."""
    way = {"notes": [], "helpers": [], "tools": [], "rounds": 0, "system": "", "clock": "", "prompt_chars": 0}
    for c in calls:
        req = c["request"] or {}
        if "chat/completions" not in c["path"]:
            way["helpers"].append({"what": c["path"].rsplit("/", 1)[-1], "seconds": round(c["end"] - c["start"], 2)})
            continue
        text, tools = stream_of(c["response"])
        schema = ((req.get("response_format") or {}).get("json_schema") or {}).get("schema")
        if schema is not None or not req.get("stream"):
            fields = list((schema or {}).get("properties") or {"text": 0})
            name = next((HELPERS[f] for f in fields if f in HELPERS), ",".join(fields))
            way["helpers"].append({"what": name, "said": text[:300], "seconds": round(c["end"] - c["start"], 2)})
            continue
        way["rounds"] += 1
        if way["rounds"] == 1:
            way["tools"] += given_calls(req["messages"])
        way["tools"] += [{"name": t["name"], "arguments": t["arguments"][:300]} for t in tools]
        if way["rounds"] == 1:
            users = [m for m in req["messages"] if m["role"] == "user"]
            last = users[-1]["content"] if users else ""
            way["notes"] = notes_of(last if isinstance(last, str) else json.dumps(last, ensure_ascii=False))
            way["system"] = hashlib.sha256(str(req["messages"][0]["content"]).encode()).hexdigest()[:12]
            way["prompt_chars"] = sum(len(str(m.get("content") or "")) for m in req["messages"])
            way["history"] = len(req["messages"])
            way["clock"] = clock_of(json.dumps(req["messages"], ensure_ascii=False))
    return way


def written_by(calls):
    """The requests of a turn that wrote the answer, as the model got them: what `blame` asks again."""
    return [c["request"] for c in calls if "chat/completions" in c["path"] and c["request"].get("stream") and not c["request"].get("response_format")]


# ---------------------------------------------------------------- the server of the exam


CHANGED = {}  # the settings of --set


def env_file():
    out = {}
    for line in (REPO / ".env").read_text(encoding="utf-8").splitlines():
        m = re.match(r"\s*([A-Z_0-9]+)\s*=\s*(.*?)\s*$", line)
        if m:
            out[m[1]] = m[2].strip("\"'")
    return {**out, **CHANGED}


def server_env(run_dir):
    """The settings of the live server, with everything that could reach a person, the live data or money taken out."""
    env = {k: v for k, v in os.environ.items() if not SECRET.search(k)}
    env.update({k: v for k, v in env_file().items() if not SECRET.search(k) or NOT_SECRET.search(k)})
    env.update({
        "DATABASE_URL": DSN, "LISTEN_ADDR": f"127.0.0.1:{SERVER_PORT}", "LLM_BASE_URL": f"http://127.0.0.1:{PROXY_PORT}/v1",
        "TELEGRAM_BOT_TOKEN": "", "TELEGRAM_ALLOWED_CHAT_IDS": "", "ORACLE_TOKEN": "", "PAID_LLM_ENABLED": "false",
        "DEEPSEEK_OCR_ENABLED": "false", "DIGEST_ENABLED": "false", "WAYBACK_ENABLED": "false",
        # web_search asks for a key; its address is the proxy's.
        "DEEPSEEK_API_KEY": "exam", "EXAM_WEB_URL": f"http://127.0.0.1:{PROXY_PORT}/web",
        "EXAM_CLOCK": str(run_dir / "clock.txt"), "FILES_DIR": str(run_dir / "files"), "BACKUP_DIR": str(run_dir / "backups"),
    })
    return env


def exam_sources(run_dir):
    """The files of the agent, of the answers of the code and of the sender of the reminders with the clock and the internet of
    the exam: {file: what is built}."""
    overlay, agent = {}, REPO / "internal" / "agent"
    answers, sender = agent / "codeanswers", REPO / "internal" / "reminders"
    changed = run_dir / "overlay"
    shutil.rmtree(changed, ignore_errors=True)
    changed.mkdir(parents=True)
    overlay[str(agent / "zz_exam_clock.go")] = str(HERE / "exam_clock.go.txt")
    for package in (answers, sender):
        (changed / package.name).mkdir()
        clock = (HERE / "exam_clock.go.txt").read_text(encoding="utf-8").replace("package agent\n", f"package {package.name}\n", 1)
        own = changed / package.name / "zz_exam_clock.go"
        own.write_text(clock + "\nvar promptClock = time.Now // this package has no clock of its own\n", encoding="utf-8")
        overlay[str(package / "zz_exam_clock.go")] = str(own)
    desk, sends = False, False
    # The sender by the real clock sent a reminder of the frozen day in the middle of a question, and it was gone from what is
    # noted ahead (2026-12-22, 14:28).
    for f in [*agent.glob("*.go"), *answers.glob("*.go"), sender / "runner.go"]:
        # The passport of an answer (turn_way*.go) only measures times.
        if f.name.endswith("_test.go") or f.name in ("outside_queue.go", "session_lock.go", "turn_way.go"):
            continue
        src = f.read_text(encoding="utf-8")
        # A moment of the conversation, not the measuring of a time.
        new = "\n".join(line if re.search(r"start(?:ed)? := ", line) else re.sub(r"\b([Nn]ow:\s*)time\.Now,", r"\1promptClock,", line.replace("time.Now()", "promptClock()")) for line in src.split("\n"))
        if f.name == "tool_registry_impl.go":
            anchor = "httpClient: &http.Client{Timeout: 30 * time.Second},"
            if new.count(anchor) != 1:
                die("the web tools have changed: exam.py cannot put its own internet in " + f.name)
            new = new.replace(anchor, anchor + "\n\t\twebBaseURL: examWebURL,")
        if new != src:
            new += "\nvar _ time.Time // the import may have lost its last use\n"
            own = changed / (f.relative_to(agent) if f.is_relative_to(agent) else Path(sender.name) / f.name)
            own.write_text(new, encoding="utf-8")
            overlay[str(f)] = str(own)
            desk = desk or bool(re.search(r"\bNow:\s*promptClock,", new))
            sends = sends or f.parent == sender and "now: promptClock," in new
    if not desk or not sends:
        die("the clock of the reminders has changed: exam.py cannot put its own in")
    return overlay


def build(run_dir):
    """The server from the working copy, with the clock of the exam (nothing of the repository is changed)."""
    (run_dir / "overlay.json").write_text(json.dumps({"Replace": exam_sources(run_dir)}), encoding="utf-8")
    exe = run_dir / ("server.exe" if os.name == "nt" else "server")
    sh("go", "build", "-overlay", str(run_dir / "overlay.json"), "-o", str(exe), ".")
    return exe


class Server:
    def __init__(self, exe, run_dir):
        self.exe, self.dir, self.process = exe, run_dir, None

    def __enter__(self):
        shutil.rmtree(self.dir / "files", ignore_errors=True)
        (self.dir / "files").mkdir()
        self.out = open(self.dir / "server.log", "ab")
        self.process = subprocess.Popen([str(self.exe)], cwd=self.dir, env=server_env(self.dir), stdout=self.out, stderr=self.out)
        for _ in range(240):
            if self.process.poll() is not None:
                die(f"the server of the exam stopped at its start, see {self.dir / 'server.log'}")
            try:
                urllib.request.urlopen(f"http://127.0.0.1:{SERVER_PORT}/healthz", timeout=2).read()
                return self
            except OSError:
                time.sleep(0.25)
        self.__exit__()
        die("the server of the exam did not answer")

    def __exit__(self, *_):
        self.process.kill()
        self.process.wait()
        self.out.close()


def set_clock(run_dir, at):
    now = time.time()
    (run_dir / "clock.txt").write_text(f"{int(at.timestamp() * 1000)} {int(now * 1000)}")
    sql(f"UPDATE exam.clock SET at = to_timestamp({at.timestamp():.3f}), set_at = pg_catalog.clock_timestamp();")


def ask(user, session, text):
    """One message to the server: the time to the first text, the whole time, and an error if any."""
    req = urllib.request.Request(f"http://127.0.0.1:{SERVER_PORT}/chat/stream", method="POST",
                                 data=json.dumps({"session_id": session, "content": text}).encode(),
                                 headers={"Content-Type": "application/json", "X-User-ID": user})
    start, first, error, event = time.time(), None, "", ""
    try:
        with urllib.request.urlopen(req, timeout=400) as r:
            for raw in r:
                line = raw.decode("utf-8").rstrip("\r\n")
                if line.startswith("event: "):
                    event = line[7:]
                elif line.startswith("data: "):
                    if event == "error" or '"error"' in line[:12]:
                        error = line[6:300]
                    elif not event and first is None:
                        first = time.time() - start
                elif not line:
                    event = ""
    except (OSError, http.client.HTTPException) as err:
        error = repr(err)
    return first, time.time() - start, error


# ---------------------------------------------------------------- the exam


def local(text):
    return dt.datetime.fromisoformat(text).astimezone()  # the times of exam.json are of this computer


def messages_of(user, talk):
    """The real messages of a talk with her real answers, as the frozen copy holds them."""
    found = rows(f"""SELECT m.id, m.content AS q, m.created_at AS at, a.content AS real, a.created_at AS real_at FROM exam_base.messages m
        LEFT JOIN LATERAL (SELECT content, created_at FROM exam_base.messages a WHERE a.session_id = m.session_id AND a.role = 'assistant'
            AND a.created_at > m.created_at ORDER BY a.created_at LIMIT 1) a ON true
        WHERE m.user_id = {quote(user)} AND m.role = 'user' AND m.session_id = {quote(talk['session'])}
            AND m.created_at >= to_timestamp({local(talk['from']).timestamp()}) AND m.created_at < to_timestamp({local(talk['to']).timestamp()})
        ORDER BY m.created_at""")
    if not found:
        die(f"talk {talk['id']}: no messages; the list and the frozen copy do not agree")
    for m in found:
        m["at"] = dt.datetime.fromisoformat(m["at"])
        m["fixed"] = any(m["q"].startswith(f) for f in talk.get("fixed", []))
    return found


def answer_in_database(user, session):
    last = rows(f"""SELECT role, content, tool_log, answer_plan IS NOT NULL AS planned, CASE jsonb_typeof(source_chunk_ids) WHEN 'array' THEN jsonb_array_length(source_chunk_ids) ELSE 0 END AS sources
        FROM public.messages WHERE user_id = {quote(user)} AND session_id = {quote(session)} ORDER BY created_at DESC LIMIT 1""")
    return last[0] if last and last[0]["role"] == "assistant" else None


def one_message(run_dir, user, session, at, text):
    wait_quiet()
    set_clock(run_dir, at)
    with LOCK:
        CALLS.clear()
    first, seconds, error = ask(user, session, text)
    with LOCK:
        calls = [c for c in CALLS if "end" in c]
    way = way_of(calls)
    if way["clock"] and f"{at.astimezone():{'%Y-%m-%d, about %H' if 'about' in way['clock'] else '%Y-%m-%d'}}" not in way["clock"]:
        die(f"the clock of the server is wrong: {way['clock']} for a message of {at.astimezone()}")
    stored = answer_in_database(user, session)
    if not stored and not error:
        error = "no answer was stored"
    return {"q": text, "answer": (stored or {}).get("content", ""), "error": error, "first": first and round(first, 2), "seconds": round(seconds, 2),
            "sources": (stored or {}).get("sources", 0), "tool_log": (stored or {}).get("tool_log"), **way, "requests": written_by(calls)}


TOOL_CHECKS = ("tool", "no_tool")


def about_tools(expect):
    """A tool is chosen in the first round of a turn, the words are written in the last one."""
    return any(k in expect for k in TOOL_CHECKS)


def check(task, row):
    """What a task must do: a list of what is wrong, empty when it is right."""
    wrong, tools = [], [t["name"] for t in row["tools"]]
    want = task.get("expect", {})
    if "tool" in want and want["tool"] not in tools:
        wrong.append(f"no {want['tool']} (tools: {', '.join(tools) or 'none'})")
    if want.get("no_tool") and tools:
        wrong.append("a tool: " + ", ".join(tools))
    if want.get("by_code") and row["rounds"]:
        wrong.append("the model wrote it, not the code")
    if "answer" in want and not re.search(want["answer"], row["answer"], re.I):
        wrong.append(f"the answer does not hold /{want['answer']}/")
    if "not_answer" in want and re.search(want["not_answer"], row["answer"], re.I):
        wrong.append(f"the answer holds /{want['not_answer']}/")
    if "question" in want and want["question"] != ("?" in row["answer"]):
        wrong.append("no question" if want["question"] else "a question")
    if "longest" in want and len(row["answer"]) > want["longest"]:
        wrong.append(f"{len(row['answer'])} characters, more than {want['longest']}")
    return wrong


def run(args):
    exam_file = HOME / "exam.json"
    if not exam_file.exists() or not (HOME / "base.json").exists():
        die(f"{HOME} holds no exam.json or no frozen copy: see README.md, then `refresh`")
    exam = json.loads(exam_file.read_text(encoding="utf-8"))
    user, picked = exam["user"], ("short" if args.short else "full")
    talks = [t for t in exam["talks"] if not args.short or t.get("short")]
    tasks = [t for t in exam["tasks"] if not args.short or t.get("short")]
    if args.only:
        talks = [t for t in talks if t["id"] in args.only.split(",")]
        tasks = [t for t in tasks if t["id"] in args.only.split(",")]
        picked = "only " + args.only
    else:
        take_thumbs(user)
    bad_ones = [c for c in cases.asked(cases.read(HOME / "cases.json")) if not args.only or c["id"] in args.only.split(",")]
    if not talks and not tasks and not bad_ones:
        die(f"nothing is called {args.only}")
    reps = args.reps or (1 if args.short else 2)
    for one in args.set or []:
        name, _, value = one.partition("=")
        if SECRET.search(name) and not NOT_SECRET.search(name):
            die(f"--set {name}: not a setting to change for an exam")
        CHANGED[name] = value

    run_dir = HOME / "run"
    run_dir.mkdir(parents=True, exist_ok=True)
    (run_dir / "server.log").unlink(missing_ok=True)
    shutil.rmtree(run_dir / "migrations", ignore_errors=True)
    shutil.copytree(REPO / "migrations", run_dir / "migrations")
    started = time.time()
    meta = version(picked, reps, args.label)
    exe = build(run_dir)
    start_database()
    proxy = http.server.ThreadingHTTPServer(("127.0.0.1", PROXY_PORT), Proxy)
    threading.Thread(target=proxy.serve_forever, daemon=True).start()
    # A migration newer than the copy goes into the schema of the server, not into the exam's own.
    sh("go", "run", "./cmd/migrate", env={**os.environ, "DATABASE_URL": DSN + "&search_path=public"})

    out = []
    try:
        for rep in range(1, reps + 1):
            for talk in talks:
                msgs = messages_of(user, talk)
                sql("SELECT exam.reset();" + back_to(user, msgs[0]["at"]))
                with Server(exe, run_dir):  # a new one: what it remembers of a conversation is of another time
                    for n, m in enumerate(msgs, 1):
                        if m["fixed"]:
                            sql(f"""INSERT INTO public.messages (user_id, session_id, role, content, created_at) VALUES
                                ({quote(user)}, {quote(talk['session'])}, 'user', {quote(m['q'])}, {quote(m['at'].isoformat())}),
                                ({quote(user)}, {quote(talk['session'])}, 'assistant', {quote(m['real'])}, {quote(m['real_at'])});""")
                            continue
                        row = one_message(run_dir, user, talk["session"], m["at"], m["q"])
                        out.append({"id": f"{talk['id']}{n}", "kind": talk.get("kind", "talk"), "rep": rep, **row})
                        show(out[-1])
                    wait_quiet()
            sql("SELECT exam.reset();")
            if tasks:
                with Server(exe, run_dir):
                    for task in tasks:
                        sql("SELECT exam.reset();" + back_to(user, local(task["at"])))
                        for before in task.get("before", []):  # what must be said first
                            one_message(run_dir, user, task["session"], local(task["at"]) - dt.timedelta(minutes=1), before)
                        row = one_message(run_dir, user, task["session"], local(task["at"]), task["q"])
                        out.append({"id": task["id"], "kind": "task", "rep": rep, "wrong": check(task, row), **row})
                        show(out[-1])
                    wait_quiet()
        # A mistake that comes in one answer of two is not to be missed: one repetition more than the rest.
        ask_cases(exe, run_dir, user, bad_ones, reps + (reps > 1), out)
        sql("SELECT exam.reset();")
    finally:
        proxy.shutdown()
        stop_database()
    meta["minutes"] = round((time.time() - started) / 60, 1)

    name = f"{dt.datetime.now().astimezone():%Y-%m-%d_%H%M}_{meta['commit']}{'+' if meta['dirty'] else ''}{'_short' if args.short else ''}"
    where = HOME / "snapshots" / name
    if args.only:  # a look at a few messages is no snapshot
        where = HOME / "looks" / name
    where.mkdir(parents=True)
    (where / "meta.json").write_text(json.dumps(meta, ensure_ascii=False, indent=1), encoding="utf-8")
    asked = {f"{a['id']}/{a['rep']}": a.pop("requests") for a in out}
    with gzip.open(where / "requests.json.gz", "wt", encoding="utf-8") as f:
        json.dump(asked, f, ensure_ascii=False)
    (where / "answers.json").write_text(json.dumps(out, ensure_ascii=False, indent=1), encoding="utf-8")
    if meta["dirty"]:
        (where / "changes.diff").write_text(sh("git", "diff", "HEAD"), encoding="utf-8")
    print(f"\n{where}  ({meta['minutes']} min)")
    if args.only:
        return
    previous = args.against and find(args.against) or last_before(name, picked)
    text = report(where, previous)
    diary(name, meta, text)
    if not args.no_blame and red_lights(where, previous):
        find_blame(where, previous)


def back_to(user, at):
    """The database as it was before a moment: what was said later is not there, nor a summary that knows it. The report of
    the bills counts as sent: the bills have the clock of this computer (now() of the database is the exam's), and from the
    1st to the 7th of a month the server wrote it into the conversation, newer than every answer of the exam (2027-01-02:
    seven answers read as a report)."""
    t = f"to_timestamp({at.timestamp():.3f})"
    return (f"DELETE FROM public.messages WHERE user_id = {quote(user)} AND created_at >= {t};"
            f"DELETE FROM public.session_summaries WHERE user_id = {quote(user)} AND covered_until_at >= {t};"
            f"INSERT INTO public.bill_reports (user_id, month, session_id) VALUES ({quote(user)}, {quote(today()[:7] + '-01')}, 'exam') ON CONFLICT DO NOTHING;")


# ---------------------------------------------------------------- the bad answers (cases.py)

KEPT = ("id", "session_id", "role", "content", "created_at", "source_chunk_ids", "tool_log", "answer_plan", "mode")


def ask_cases(exe, run_dir, user, bad_ones, reps, out):
    """The bad answers asked again, each as it was; a new server for every repetition, as for the tasks."""
    for rep in range(1, reps + 1) if bad_ones else ():
        with Server(exe, run_dir):
            for case in bad_ones:
                sql("SELECT exam.reset();" + back_to(user, local(case["at"])) + said_before(user, case))
                row = one_message(run_dir, user, case["session"], local(case["at"]), case["q"])
                out.append({"id": case["id"], "kind": "case", "rep": rep, "wrong": check(case, row), **row})
                show(out[-1])
                wait_quiet()


def said_before(user, case):
    """What was said before a bad answer and is not in the frozen copy: the case brings it itself, so a new one needs no
    new copy. The conversation may have been put away since: its messages go back under the name they had."""
    if not case["talk"]:
        return ""
    names = ", ".join(KEPT)
    return (f"INSERT INTO public.messages (user_id, is_analyzed, diary_checked, {names}) SELECT {quote(user)}, true, true, {names} "
            f"FROM json_populate_recordset(NULL::public.messages, {quote(json.dumps(case['talk'], ensure_ascii=False))}) "
            "ON CONFLICT (id) DO UPDATE SET session_id = EXCLUDED.session_id;")


def living_answers(user, only_thumbs_down=False):
    """Her answers in the living chat, each with the message it answers and its passport."""
    thumbs = "JOIN message_ratings r ON r.message_id = a.id AND r.rating < 0" if only_thumbs_down else ""
    return living(f"""SELECT a.id AS answer_id, replace(a.session_id, 'archived:', '') AS session, a.session_id AS kept_in, u.created_at AS at, u.content AS q, a.content AS bad, w.way
        FROM messages a {thumbs} LEFT JOIN answer_ways w ON w.message_id = a.id
        LEFT JOIN LATERAL (SELECT content, created_at FROM messages u WHERE u.user_id = a.user_id AND u.session_id = a.session_id AND u.role = 'user'
            AND u.created_at < a.created_at ORDER BY u.created_at DESC LIMIT 1) u ON true
        WHERE a.user_id = {quote(user)} AND a.role = 'assistant' ORDER BY a.created_at""")


def talk_before(user, answer):
    """The messages before the one a bad answer answers, oldest first (both channels: they are one conversation)."""
    found = living(f"""SELECT {', '.join(KEPT)} FROM messages WHERE user_id = {quote(user)} AND created_at < {quote(answer['at'])}::timestamptz
        ORDER BY created_at DESC LIMIT {cases.TALK_BEFORE}""")
    return [{**m, "session_id": answer["session"] if m["session_id"] == answer["kept_in"] else m["session_id"]} for m in reversed(found)]


def take_thumbs(user):
    """Every answer with a new 👎 goes into the list by itself."""
    known = cases.read(HOME / "cases.json")
    ids = {c["answer_id"] for c in known}
    new = cases.with_thumbs(known, [(a, talk_before(user, a)) for a in living_answers(user, only_thumbs_down=True) if a["answer_id"] not in ids and a["q"]], today())
    if new:
        cases.write(HOME / "cases.json", known + new)
        print(f"{len(new)} нови отговора с 👎 влизат в изпита: " + ", ".join(c["id"] for c in new) + " (exam.py case: списъкът)", flush=True)


def today():
    return f"{dt.date.today():%Y-%m-%d}"


def earlier(name):
    """(name, answers) of the snapshots before one, oldest first: what a case did then. A trial says nothing of the code."""
    return [(p.name, load(p)) for p in snapshots() if p.name < name and not json.loads((p / "meta.json").read_text(encoding="utf-8")).get("trial")]


def list_cases(_):
    known, last = cases.read(HOME / "cases.json"), snapshots()[-1:]
    print(cases.listing(known, load(last[0]) if last else [], earlier(last[0].name) if last else [], check))


def add_case(args):
    known, user = cases.read(HOME / "cases.json"), json.loads((HOME / "exam.json").read_text(encoding="utf-8"))["user"]
    answer = cases.picked(living_answers(user), args.answer_words)
    case, blind = cases.made(answer, talk_before(user, answer) if answer["q"] else [], known, args.why, cases.expect_of(args), today(), check)
    cases.write(HOME / "cases.json", [*known, case])
    print(cases.listing([case], [], [], check))
    if blind:
        print(f"     {', '.join(blind)}: не е проверено върху лошия отговор, той няма паспорт")


def change_case(args):
    known, user = cases.read(HOME / "cases.json"), json.loads((HOME / "exam.json").read_text(encoding="utf-8"))["user"]
    case = next((c for c in known if c["id"] == args.id), None)
    if case is None:
        raise cases.Wrong(f"няма {args.id} в списъка")
    if args.drop:
        case["dropped"], case["talk"] = today(), []
    else:
        case["expect"], case["why"] = cases.expect_of(args) or case["expect"], args.why or case["why"]
        case.pop("dropped", None)
        way = next((a["way"] for a in living_answers(user) if a["answer_id"] == case["answer_id"]), None)
        blind = cases.tried(case, way, check)
        if blind:
            print(f"{', '.join(blind)}: не е проверено върху лошия отговор, той няма паспорт")
    cases.write(HOME / "cases.json", known)
    print(cases.listing([case], [], [], check) if not args.drop else f"{args.id} вече не се пита")


def show(r):
    tools = ",".join(t["name"] for t in r["tools"])
    print(f"{r['id']:5} r{r['rep']} {r['seconds']:5.1f}s {'/'.join(r['notes'])} {tools} {r['error'] or ''} {'WRONG: ' + '; '.join(r['wrong']) if r.get('wrong') else ''}"
          f"| {r['q'][:40]} => {r['answer'][:90]}".replace("\n", " "), flush=True)


# ---------------------------------------------------------------- the diary of the versions


def version(picked, reps, label):
    """What answered: the code, the settings, the prompts, the model, the frozen copy, the list of messages."""
    prompts = {f.name: digest(f.read_text(encoding="utf-8")) for f in sorted((REPO / "internal" / "prompts").glob("*.tmpl"))}
    env = env_file()
    over = Path(env["PROMPTS_DIR"]) if env.get("PROMPTS_DIR") else None
    model = {}
    try:
        health = json.load(urllib.request.urlopen(f"http://{MODEL[0]}:{MODEL[1]}/api/v1/health", timeout=10))
        for m in health.get("all_models_loaded", []):
            if m.get("launch_command") and m.get("backend_url"):
                model[m.get("checkpoint", "?")] = " ".join(a for a in m["launch_command"][1:] if "\\" not in a and "/" not in a)
    except (OSError, ValueError) as err:
        die(f"the local model does not answer: {err}")
    return {
        "label": label or "", "exam": picked, "reps": reps, "at": dt.datetime.now().astimezone().isoformat(timespec="seconds"),
        # A look at "what if" (--set): the next exam is not compared with it.
        "trial": bool(CHANGED),
        "commit": sh("git", "rev-parse", "--short", "HEAD").strip(), "subject": sh("git", "log", "-1", "--format=%s").strip(),
        "dirty": bool(sh("git", "status", "--porcelain", "--untracked-files=no").strip()),
        "settings": {k: ("(set)" if v else "") if SECRET.search(k) and not NOT_SECRET.search(k) else v for k, v in sorted(env.items())},
        "prompts": prompts, "prompt_overrides": {f.name: digest(f.read_text(encoding="utf-8")) for f in sorted(over.glob("*"))} if over and over.is_dir() else {},
        "model": model, "base": json.loads((HOME / "base.json").read_text(encoding="utf-8")),
        "list": digest((HOME / "exam.json").read_text(encoding="utf-8")),
    }


def digest(text):
    return hashlib.sha256(text.replace("\r\n", "\n").encode()).hexdigest()[:10]


def snapshots():
    return sorted(p for p in (HOME / "snapshots").glob("*") if (p / "answers.json").exists())


def find(name):
    hits = [p for p in snapshots() if name in p.name]
    if len(hits) != 1:
        die(f"{len(hits)} snapshots match {name!r}")
    return hits[0]


def last_before(name, picked):
    """The newest snapshot of the same exam (the same list, whole or short) that is no trial; None for none."""
    want = digest((HOME / "exam.json").read_text(encoding="utf-8"))
    for p in reversed(snapshots()):
        m = json.loads((p / "meta.json").read_text(encoding="utf-8"))
        if p.name < name and m["exam"] == picked and m["list"] == want and not m.get("trial"):
            return p
    return None


def diary(name, meta, text):
    f = HOME / "versions.md"
    if not f.exists():
        f.write_text("# Дневник на версиите\n\n| снимка | какво е сменено | код | резултат |\n|---|---|---|---|\n", encoding="utf-8")
    verdict = text.split("\n", 3)[2]
    with f.open("a", encoding="utf-8") as out:
        out.write(f"| {name} | {meta['label'] or '-'} | {meta['commit']} {meta['subject'][:80]} | {verdict} |\n")


# ---------------------------------------------------------------- the comparison

TICS = {
    "„Надявам се“": r"(?i)надявам се",
    "„Има нещо …“": r"(?i)има нещо\W",
    "„Разбирам те“ в началото": r"(?i)^\W*(?:напълно те разбирам|разбирам те|чувам те)",
    "„тук съм за теб“": r"(?i)(?:съм тук|тук съм)\s+(?:до|с|за)\s+теб",
    "„Виждам те / Предвиждам те“": r"(?i)(?:виждам|представям си) те",
    "„спокой…“": r"(?i)спокой",
}


def sentences(s):
    return [p.strip() for p in re.split(r"(?<=[.!?…])\s+|\n+", s) if re.search(r"\w", p)]


def looped(s):
    """The same sentence again and again (seen once, 2026-12-21: 10 609 characters)."""
    c = Counter(p.lower() for p in sentences(s) if len(p) > 15)
    return len(s) > 6000 or bool(c) and max(c.values()) >= 3


def start_of(text):
    return " ".join(re.findall(r"\w+", text.lower())[:2])


TALKS = ("talk", "low")  # the kinds of the replies that are counted; a task and a bad answer are asked for one thing


def judges(answers):
    """The things that are counted in a text: name -> (in which kinds of talk, is it in this text)."""
    both = TALKS
    out = {
        "отговори с въпрос (обикновен разговор)": (("talk",), lambda t: "?" in t),
        "отговори с въпрос (оплакване)": (("low",), lambda t: "?" in t),
        "два и повече въпроса": (both, lambda t: t.count("?") > 1),
    }
    for name, pattern in TICS.items():
        out[name] = (both, lambda t, p=pattern: bool(re.search(p, t)))
    starts = Counter(start_of(a["answer"]) for a in answers if a["kind"] in both)
    out["начала, повторени 3+ пъти"] = (both, lambda t: starts[start_of(t)] >= 3)
    return out


def rates(answers):
    """The shares that are compared: name -> (how many, of how many)."""
    out = {}
    for name, (kinds, holds) in judges(answers).items():
        of = [a for a in answers if a["kind"] in kinds]
        out[name] = (sum(holds(a["answer"]) for a in of), len(of))
    return out


def z_of(a, b):
    """The distance of two shares in standard errors."""
    (x1, n1), (x2, n2) = a, b
    if not n1 or not n2:
        return 0.0
    p = (x1 + x2) / (n1 + n2)
    se = math.sqrt(p * (1 - p) * (1 / n1 + 1 / n2))
    return (x2 / n2 - x1 / n1) / se if se else 0.0


def median(v):
    v = sorted(v)
    return v[len(v) // 2] if v else 0


def mean_z(a, b):
    def var(v, m):
        return sum((x - m) ** 2 for x in v) / max(len(v) - 1, 1)
    if len(a) < 2 or len(b) < 2:
        return 0.0
    ma, mb = sum(a) / len(a), sum(b) / len(b)
    se = math.sqrt(var(a, ma) / len(a) + var(b, mb) / len(b))
    return (mb - ma) / se if se else 0.0


RED, YELLOW = 2.6, 2.0  # standard errors; see README.md, written before the first exam


def light(z):
    return "🔴" if abs(z) >= RED else "🟡" if abs(z) >= YELLOW else ""


def by_id(answers):
    out = {}
    for a in answers:
        out.setdefault(a["id"], []).append(a)
    return out


def tools_of(a):
    return " + ".join(t["name"] for t in a["tools"]) or ("кодът" if not a["rounds"] else "без инструмент")


def load(folder, name="answers.json"):
    if folder is None or not (folder / name).exists():
        return None
    if name.endswith(".gz"):
        with gzip.open(folder / name, "rt", encoding="utf-8") as f:
            return json.load(f)
    return json.loads((folder / name).read_text(encoding="utf-8"))


# What an answer is by itself, whatever was before: the words of the report and how it is seen in a text.
BROKEN = {"празен отговор": lambda t: not t.strip(), "зациклен текст": looped}


def broken(a):
    if a["error"]:
        return "грешка: " + a["error"][:120]
    return next((name for name, holds in BROKEN.items() if holds(a["answer"]) and (a["rounds"] or name == "празен отговор")), "")


def returned(new_dir, new):
    """id -> case, of the bad answers that had been repaired and are back."""
    if not any(a["kind"] == "case" for a in new):
        return {}
    before = earlier(new_dir.name)
    return {c["id"]: c for c in cases.asked(cases.read(HOME / "cases.json")) if cases.state(c, new, before, check)[0] == cases.RETURNED}


def red_lights(new_dir, old_dir):
    """The red lights of a report as blame.py asks for them: (the lights, what cannot be asked again and why)."""
    new, old = load(new_dir), load(old_dir) or []
    new_by, old_by, out, unasked = by_id(new), by_id(old), [], []

    def of_talk(holds):
        # An answer that is only a call of a tool says nothing about her words.
        return lambda text, tools: None if tools and not text.strip() else holds(text)
    for a in new:
        what = broken(a)
        if what.startswith("грешка"):
            unasked.append((f"{a['id']} (повторение {a['rep']}): {what}", "сървърът спря преди отговора, виж run/server.log и backend.log"))
        elif what:
            out.append(blame.Light(f"{a['id']} (повторение {a['rep']}): {what}", lambda text, tools, h=BROKEN[what]: h(text) and not tools, True, [(a["id"], a["rep"])]))
    tasks = {t["id"]: t for t in json.loads((HOME / "exam.json").read_text(encoding="utf-8"))["tasks"]} if any(a["kind"] == "task" for a in new) else {}
    back = returned(new_dir, new)
    tasks |= back
    for id_, group in new_by.items():
        if group[0]["kind"] == "case":
            if id_ not in back:
                continue
            group = [{**a, "wrong": check(back[id_], a)} for a in group if not a["error"]]
        if not all(a.get("wrong") for a in group):
            continue
        name, want = f"{id_} „{group[0]['q'][:60]}“: {group[0]['wrong'][0]}", tasks.get(id_, {}).get("expect", {})
        if want.get("by_code") or not want or not any(a["rounds"] for a in group):
            unasked.append((name, "отговора го решава кодът, не моделът: виж пътя на съобщението (паспорта)"))
            continue
        # A tool is chosen in the first round, the words are written in the last one.
        about_tool = {k: v for k, v in want.items() if k in ("tool", "no_tool")}
        first = bool(about_tool and any(check({"expect": about_tool}, a) for a in group))
        part = about_tool if first else {k: v for k, v in want.items() if k not in about_tool}
        out.append(blame.Light(name, lambda text, tools, p=part: bool(check({"expect": p}, {"tools": [{"name": t} for t in tools], "rounds": 1, "answer": text})),
                               True, [(id_, a["rep"]) for a in group], first_round=first))
    if not old:
        return (out, unasked) if out or unasked else None

    r_new, r_old = rates(new), rates(old)
    for name, (kinds, holds) in judges(new).items():
        z = z_of(r_old[name], r_new[name])
        if light(z) != "🔴":
            continue
        up, mine = z > 0, [a for a in new if a["kind"] in kinds and a["rounds"]]
        was = {id_: sum(holds(a["answer"]) for a in group) / len(group) for id_, group in old_by.items()}
        # Where it is now what it was not: the replies that differ most from the older snapshot go first.
        bad = sorted((a for a in mine if holds(a["answer"]) == up), key=lambda a: was.get(a["id"], 0.5) if up else -was.get(a["id"], 0.5))
        out.append(blame.Light(name, of_talk(holds), up, [(a["id"], a["rep"]) for a in bad]))
    chat_new, chat_old = [a for a in new if a["kind"] in TALKS], [a for a in old if a["kind"] in TALKS]
    z = mean_z([len(a["answer"]) for a in chat_old], [len(a["answer"]) for a in chat_new])
    if light(z) == "🔴":
        was = {id_: sum(len(a["answer"]) for a in group) / len(group) for id_, group in old_by.items()}
        moved = sorted((a for a in chat_new if a["rounds"] and a["id"] in was), key=lambda a: (was[a["id"]] - len(a["answer"])) * (1 if z > 0 else -1))
        out.append(blame.Light("дължина на отговора", of_talk(len), z > 0, [(a["id"], a["rep"]) for a in moved], is_share=False))
    return (out, unasked) if out or unasked else None


def parts_for(folder, lights):
    """case -> the parts of its request, for the replies of the lights that the snapshot has requests of."""
    kept, out = load(folder, "requests.json.gz") or {}, {}
    for one in lights:
        for id_, rep in one.bad:
            asked = kept.get(f"{id_}/{rep}") or kept.get(f"{id_}/1")
            if asked:
                out[(one.first_round, id_, rep)] = blame.parts_of(asked[0 if one.first_round else -1], lambda note: (notes_of(note) or ["план на задачата"])[0])
    return out


def find_blame(new_dir, old_dir, quick=False):
    """Asks the replies behind the red lights again, part by part, and writes who is to blame."""
    found = red_lights(new_dir, old_dir)
    if not found:
        print("Няма червени светлини: няма кого да се обвинява.")
        return
    lights, unasked = found
    if load(new_dir, "requests.json.gz") is None:
        die(f"{new_dir.name} was made before the requests were kept: run the exam again")
    started, new, old = time.time(), parts_for(new_dir, lights), parts_for(old_dir, lights) if old_dir else {}
    unasked += [(one.name, "няма запазена заявка към модела") for one in lights if not any((one.first_round, *c) in new for c in one.bad)]
    notes = []
    if old_dir and not old:
        notes.append("старата снимка няма запазени заявки: личи само какво помага, когато се махне, не и какво е сменено.")
    if old_dir and json.loads((old_dir / "meta.json").read_text(encoding="utf-8")).get("model") != json.loads((new_dir / "meta.json").read_text(encoding="utf-8")).get("model"):
        notes.append("моделът или настройките му са сменени между снимките; тук всичко е питано с днешния модел.")
    print("\nКой е виновен:", flush=True)
    verdicts, rare = blame.blame(lights, new, old, blame.ask_model(lambda: http.client.HTTPConnection(*MODEL, timeout=600)), lambda line: print(line, flush=True), quick)
    text = blame.text_of(verdicts, rare, unasked, old_dir.name if old_dir else "нищо", notes)
    (new_dir / (f"blame_vs_{old_dir.name}.md" if old_dir else "blame.md")).write_text(text, encoding="utf-8")
    print(f"\n{text}\n({(time.time() - started) / 60:.1f} min)")


def blame_command(args):
    new_dir = find(args.new) if args.new else (snapshots() or [die("no snapshots yet")])[-1]
    meta = json.loads((new_dir / "meta.json").read_text(encoding="utf-8"))
    find_blame(new_dir, find(args.against) if args.against else last_before(new_dir.name, meta["exam"]), args.quick)


# ---------------------------------------------------------------- another text, tried


def try_text(args):
    """New words for the prompt or a note, on the requests of the newest exam. Writes a table and a blind sheet."""
    folder = find(args.snapshot) if args.snapshot else next((p for p in reversed(snapshots()) if (p / "requests.json.gz").exists()
                                                             and not json.loads((p / "meta.json").read_text(encoding="utf-8")).get("trial")), None)
    if folder is None:
        die("no snapshot holds the requests to the model: run the exam once")
    answers, kept = load(folder), load(folder, "requests.json.gz")
    if kept is None:
        die(f"{folder.name} was made before the requests were kept")

    all_tools = max((r.get("tools") or [] for asked in kept.values() for r in asked), key=len, default=[])

    def parts(a):
        asked = kept[f"{a['id']}/{a['rep']}"]
        request = tryout.unforced(asked[0], all_tools) if a["kind"] == "task" else asked[0] if a["kind"] == "case" and about_tools(known[a["id"]]["expect"]) else asked[-1]
        return blame.parts_of(request, lambda note: (notes_of(note) or ["план на задачата"])[0])
    first = [a for a in answers if a["rep"] == 1 and kept.get(f"{a['id']}/1")]
    if args.write:
        Path(args.write).write_text(tryout.prompt_text(parts(first[0])), encoding="utf-8")
        print(f"{args.write}: промптът, както е сега. Смени каквото искаш и го дай на `try` (секция, която я няма във файла, остава стара).")
        return
    changes = [tryout.of_file(Path(f).name, Path(f).read_text(encoding="utf-8")) for f in args.file]
    changes += [tryout.of_file(Path(f).name, Path(f).read_text(encoding="utf-8"), everything=True) for f in args.whole or []]
    changes += [tryout.of_words(*pair) for pair in args.replace or []]
    if not changes or len({c.name for c in changes}) != len(changes) or len(changes) >= len(tryout.LETTERS):
        raise tryout.Wrong(f"трябва поне един нов текст, най-много {len(tryout.LETTERS) - 1}, с различни имена")

    ids = args.only.split(",") if args.only else None
    talk = [a for a in first if a["kind"] in TALKS and (not ids or a["id"] in ids or re.sub(r"\d+$", "", a["id"]) in ids)]
    talk = tryout.spread(talk, 24) if args.quick else talk
    # The tools: a prompt that talks better and no longer searches is no better prompt.
    expect = {t["id"]: {k: v for k, v in t.get("expect", {}).items() if k in ("tool", "no_tool")} for t in json.loads((HOME / "exam.json").read_text(encoding="utf-8"))["tasks"]}
    tasks = [a for a in first if a["kind"] == "task" and expect.get(a["id"]) and (not ids or a["id"] in ids)]
    # The bad answers with a check: is the mistake gone with the new text? Asked with the conversation they had.
    known = {c["id"]: c for c in cases.asked(cases.read(HOME / "cases.json")) if c["expect"]}
    bad_ones = [a for a in first if a["kind"] == "case" and a["rounds"] and a["id"] in known and (not ids or a["id"] in ids)]
    say, model = (lambda line: print(line, flush=True)), blame.ask_model(lambda: http.client.HTTPConnection(*MODEL, timeout=600))
    started, said = time.time(), {("talk", a["id"], 1): a["q"] for a in talk}
    if not talk and not tasks and not bad_ones:
        raise tryout.Wrong("няма такива съобщения")
    say(f"{len(talk)} съобщения и {len(tasks)} задачи{f' и {len(bad_ones)} лоши отговора' if bad_ones else ''} от {folder.name}, {len(changes) + 1} вида, по {args.reps} отговора ...")
    got = tryout.ask({(a["kind"] if a["kind"] not in TALKS else "talk", a["id"], 1): parts(a) for a in talk + tasks + bad_ones}, changes, args.reps, model, say)

    names = [tryout.NOW, *(c.name for c in changes)]
    replies = {name: {k: v for k, v in by_case.items() if k[0] == "talk"} for name, by_case in got.items()}
    kinds = {("talk", a["id"], 1): a["kind"] for a in talk}
    # An opening is worn out when it is so in the answers of today or of any change.
    texts = [{"kind": kinds[k], "answer": t} for by_case in replies.values() for k, v in by_case.items() for t, _ in v]
    counters = {name: ({k for k in kinds if kinds[k] in of}, holds) for name, (of, holds) in judges(texts).items() if "начала" not in name}
    counters |= {name: (None, holds) for name, holds in BROKEN.items()}
    out = [f"# Проба на нов текст: {', '.join(c.name for c in changes)}", "", f"Заявките са от {folder.name}. ↑↓ = по-голямо от случайното (z ≥ 2,0), удебелено = сигурно (z ≥ 2,6).", "",
           *tryout.table(replies, changes, counters, "дължина (средно, знаци)"), ""]
    for c in changes:
        mine = list(replies[c.name])
        new, old = ([(t, said[k]) for k in mine for t, _ in replies[v][k]] for v in (c.name, tryout.NOW))
        risen = tics.hunt(new, old)
        out.append(f"**{c.name}**, нови повторени изрази: " + ("малко отговори за преценка" if risen is None else ", ".join(f"„{t.text}“ ({share((t.old, t.of_old))} → {share((t.new, t.of_new))})" for t in risen) or "няма") + ".")
    out += ["", "## Инструментите", "", "Питано в начало на разговор и без подкана от кода: така е, когато той не разпознае молбата. Гледа се разликата със „сега“.", ""]

    def right(name, case, want):
        of = got[name].get(case, [])
        return f"{sum(not check({'expect': want}, {'tools': [{'name': t} for t in tools], 'rounds': 1, 'answer': text}) for text, tools in of)} от {len(of)}"
    for a in tasks:
        out.append(f"- {a['id']} „{a['q'][:60]}“: верни " + ", ".join(f"{n} – {right(n, ('task', a['id'], 1), expect[a['id']])}" for n in names))
    calls = {name: [bool(tools) for v in by_case.values() for _, tools in v] for name in names for by_case in [replies[name]]}
    out += ["- инструмент в обикновен разговор (не трябва): " + ", ".join(f"{n} – {sum(v)} от {len(v)}" for n, v in calls.items()), ""]
    if bad_ones:
        out += ["## Лошите отговори", ""]
        for a in bad_ones:
            want = {k: v for k, v in known[a["id"]]["expect"].items() if k in TOOL_CHECKS or not about_tools(known[a["id"]]["expect"])}
            out.append(f"- {a['id']} „{a['q'][:60]}“ (беше: {known[a['id']]['why']}): верни " + ", ".join(f"{n} – {right(n, ('case', a['id'], 1), want)}" for n in names))
        out.append("")
    out += ["Това са единични отговори върху старата история. Преди включване: целият изпит (`run`), където новите ѝ отговори влизат в историята.", ""]

    where = HOME / "tries" / f"{dt.datetime.now():%Y-%m-%d_%H%M%S}"
    where.mkdir(parents=True)
    page, key = tryout.sheet(replies, changes, said, args.pairs, where.name)
    for name, text in {"report.md": "\n".join(out), "sheet.md": page, "key.json": json.dumps(key, ensure_ascii=False, indent=1), "answers.json": tryout.saved(got)}.items():
        (where / name).write_text(text, encoding="utf-8")
    for i, f in enumerate([*args.file, *(args.whole or [])], 1):
        shutil.copy(f, where / f"text_{i}_{Path(f).name}")
    print("\n" + "\n".join(out) + f"\nСляп лист: {where / 'sheet.md'}  ({(time.time() - started) / 60:.1f} min)")


def open_sheet(args):
    """The choices of the person on the newest blind sheet."""
    where = sorted(p for p in (HOME / "tries").glob("*") if (p / "key.json").exists())
    if not where:
        die("no blind sheet yet")
    counts = tryout.opened(json.loads((where[-1] / "key.json").read_text(encoding="utf-8")), " ".join(args.choices))
    line = ", ".join(f"{name}: {n}" for name, n in counts.items())
    (where[-1] / "choices.txt").write_text(f"{' '.join(args.choices)}\n{line}\n", encoding="utf-8")
    print(line)


def report(new_dir, old_dir):
    new, meta = json.loads((new_dir / "answers.json").read_text(encoding="utf-8")), json.loads((new_dir / "meta.json").read_text(encoding="utf-8"))
    old = json.loads((old_dir / "answers.json").read_text(encoding="utf-8")) if old_dir else []
    old_meta = json.loads((old_dir / "meta.json").read_text(encoding="utf-8")) if old_dir else {}
    red, yellow, body = [], [], []

    # What is broken by itself, whatever was before.
    for a in new:
        what = broken(a)
        if what:
            red.append(f"{a['id']} (повторение {a['rep']}): {what}")
    new_by, old_by = by_id(new), by_id(old)
    for id_, group in new_by.items():
        wrong = [a for a in group if a.get("wrong") and a["kind"] == "task"]
        if wrong:
            before = sum(bool(a.get("wrong")) for a in old_by.get(id_, []))
            line = f"{id_} „{group[0]['q'][:60]}“ сгреши {len(wrong)} от {len(group)} (преди {before} от {len(old_by.get(id_, []))}): {wrong[0]['wrong'][0]}"
            (red if len(wrong) == len(group) else yellow).append(line)

    body += ["## Числата", "", "| | преди | сега | |", "|---|---|---|---|"]
    r_new, r_old = rates(new), rates(old)
    for name, b in r_new.items():
        a = r_old.get(name, (0, 0))
        mark = light(z_of(a, b))
        body.append(f"| {name} | {share(a)} | {share(b)} | {mark} |")
        if mark:
            (red if mark == "🔴" else yellow).append(f"{name}: {share(a)} → {share(b)}")
    chat_new, chat_old = [a for a in new if a["kind"] in TALKS], [a for a in old if a["kind"] in TALKS]
    size_new, size_old = [len(a["answer"]) for a in chat_new], [len(a["answer"]) for a in chat_old]
    mark = light(mean_z(size_old, size_new))
    body.append(f"| дължина на отговора (средно, знаци) | {sum(size_old) // max(len(size_old), 1) or '–'} | {sum(size_new) // max(len(size_new), 1)} | {mark} |")
    if mark:
        (red if mark == "🔴" else yellow).append(f"дължина на отговора: {sum(size_old) // len(size_old)} → {sum(size_new) // len(size_new)} знака")
    for name, key in (("време до първия текст (медиана, s)", "first"), ("време на целия отговор (медиана, s)", "seconds")):
        a, b = median([x[key] for x in chat_old if x[key]]), median([x[key] for x in chat_new if x[key]])
        mark = "🟡" if a and b > 1.5 * a else ""
        body.append(f"| {name} | {a or '–'} | {b} | {mark} |")
        if mark:
            yellow.append(f"{name}: {a} → {b}")

    body += repeated(chat_new, chat_old, yellow)

    if any(a["kind"] == "case" for a in new):
        more_red, more_yellow, lines = cases.report(cases.asked(cases.read(HOME / "cases.json")), new, earlier(new_dir.name), check)
        red, yellow, body = red + more_red, yellow + more_yellow, body + lines

    body += ["", "## Пътят на съобщенията", "", "| бележка | преди | сега |", "|---|---|---|"]
    n_new, n_old = Counter(n for a in new if a["kind"] != "case" for n in a["notes"]), Counter(n for a in old if a["kind"] != "case" for n in a["notes"])
    body += [f"| {n} | {n_old[n] if old else '–'} | {n_new[n]} |" for n in sorted(set(n_new) | set(n_old))]
    changed = []
    for id_ in new_by:
        if id_ in old_by and new_by[id_][0]["kind"] != "case":
            a, b = sorted({tools_of(x) for x in old_by[id_]}), sorted({tools_of(x) for x in new_by[id_]})
            if not set(a) & set(b):
                changed.append(f"- {id_} „{new_by[id_][0]['q'][:60]}“: {' / '.join(a)} → {' / '.join(b)}")
    if changed:
        yellow.append(f"друг инструмент при {len(changed)} съобщения (виж „Сменен път“)")
        body += ["", "**Сменен път**", *changed]

    if old:
        same = ["code", "settings", "prompts", "prompt_overrides", "model", "base"]
        diff = [k for k in same[1:] if meta.get(k) != old_meta.get(k)]
        body += ["", "## Какво е различно между двете снимки", "", f"- код: {old_meta['commit']} → {meta['commit']}{' + незаписани промени' if meta['dirty'] else ''}"]
        for k in diff:
            keys = [f"{x}: {old_meta[k].get(x, '–')} → {meta[k].get(x, '–')}" for x in sorted(set(old_meta[k]) | set(meta[k])) if old_meta[k].get(x) != meta[k].get(x)]
            body.append(f"- {k}: " + "; ".join(keys))
        if "base" in diff:
            yellow.append("снимките са върху различно копие на базата: разликата може да идва от нови спомени, а не от кода")

        # The pairs for the eye: always the same choice for the same two snapshots.
        ids = [i for i in new_by if i in old_by and new_by[i][0]["kind"] in TALKS]
        random.Random(new_dir.name + old_dir.name).shuffle(ids)
        body += ["", "## Двойки за окото", ""]
        for id_ in ids[:6]:
            a, b = old_by[id_][0], new_by[id_][0]
            body += [f"**{b['q']}**", "", "> преди: " + a["answer"].strip().replace("\n", "\n> "), "", "> сега: " + b["answer"].strip().replace("\n", "\n> "), ""]

    head = "🔴 червено" if red else "🟡 жълто" if yellow else "🟢 наред"
    verdict = f"**{head}** – {len(red)} червени, {len(yellow)} жълти; сравнено с {old_dir.name if old_dir else 'нищо (първа снимка)'}"
    text = "\n".join([f"# {new_dir.name} {meta['label']}", "", verdict, "", *["- 🔴 " + r for r in red], *["- 🟡 " + y for y in yellow], "", *body, ""])
    (new_dir / (f"report_vs_{old_dir.name}.md" if old_dir else "report.md")).write_text(text, encoding="utf-8")
    print("\n" + text.split("## Двойки за окото")[0])
    return text


def repeated(new, old, yellow):
    """The tics between two snapshots, found without a list; a new expression is a yellow light."""
    new, old = [(a["answer"], a["q"]) for a in new], [(a["answer"], a["q"]) for a in old]
    risen = tics.hunt(new, old)
    if risen is None:
        return []
    out = [f"| ↑ {t.text} | {share((t.old, t.of_old))} | {share((t.new, t.of_new))} |" for t in risen]
    out += [f"| ↓ {t.text} | {share((t.new, t.of_new))} | {share((t.old, t.of_old))} |" for t in tics.hunt(old, new)]
    for t in risen:
        # A phrase of the list has its own light in the table above.
        if not t.is_word and not any(re.search(p, t.example) for p in TICS.values()):
            yellow.append(f"нов израз „{t.text}“: {share((t.old, t.of_old))} → {share((t.new, t.of_new))}")
    return ["", "## Какво повтаря (намерено без списък)", ""] + (["| | преди | сега |", "|---|---|---|", *out] if out else ["Нищо ново."])


# ---------------------------------------------------------------- the tics of the living chat

# Her answers of plain talk, each with what he wrote in the day before it (the view of migration 58).
TALK = """
SELECT to_char(n.at AT TIME ZONE 'Europe/Berlin', 'YYYY-MM-DD') AS day, m.content AS answer,
       (SELECT string_agg(u.content, E'\\n') FROM messages u
        WHERE u.user_id = m.user_id AND u.role = 'user' AND u.created_at BETWEEN m.created_at - INTERVAL '1 day' AND m.created_at) AS said
FROM answer_numbers n JOIN messages m ON m.created_at = n.at AND m.role = 'assistant'
WHERE n.kind = 'talk' ORDER BY n.at"""


def living(select):
    """Read from the live database, in a transaction that cannot write."""
    out = sh("docker", "exec", "-i", "-e", "PGOPTIONS=-c default_transaction_read_only=on", LIVE_CONTAINER,
             "psql", "-U", "postgres", "-qAt", "-v", "ON_ERROR_STOP=1", input=f"SELECT row_to_json(one_row) FROM ({select}) one_row;")
    return [json.loads(line) for line in out.splitlines() if line]


def living_talk():
    return living(TALK)


def tics_text(talk, newest):
    """What she has begun to repeat in the newest answers, for the eye of a person."""
    pairs = [(r["answer"], r["said"] or "") for r in talk]
    new, old = pairs[-newest:], pairs[:-newest]
    risen = tics.hunt(new, old)
    if risen is None:
        return f"Малко отговори за сравнение: {len(new)} нови и {len(old)} стари, трябват поне по {tics.LEAST_ANSWERS}."
    blocks = [pairs[max(0, end - newest):end] for end in range(len(pairs), 0, -newest)][:5][::-1]

    def line(t):
        course = " → ".join(f"{100 * sum(tics.holds(t.text, a) for a, _ in b) // len(b)}" for b in blocks)
        return f"  {100 * t.new // t.of_new:3d} %  {t.text}   (по {newest} отговора: {course} %)" + (f"\n         „{t.example[:110]}“" if t.example and not t.is_word else "")
    out = [f"Последните {len(new)} отговора в разговор ({talk[-len(new)]['day']} – {talk[-1]['day']}) срещу {len(old)} преди тях."]
    for title, found in (("Започнала е да повтаря:", [t for t in risen if not t.is_word]),
                         ("Думи, които зачестиха (често са от темата):", [t for t in risen if t.is_word]),
                         ("Казва го често, но и преди:", tics.habits(new, old)),
                         ("Отзвучава:", [t for t in tics.hunt(old, new) if not t.is_word])):
        if found:
            out += ["", title, *(line(t) for t in found)]
    return "\n".join(out if len(out) > 1 else [*out, "", "Нищо ново."])


def living_tics(args):
    talk = [r for r in living_talk() if not args.until or r["day"] <= args.until]
    print(tics_text(talk, args.answers) if talk else "Няма отговори.")


def share(x):
    return f"{x[0]} от {x[1]} ({100 * x[0] // x[1]} %)" if x[1] else "–"


def add_expect(p):
    """What a bad answer must be now: the words of "expect" in exam.json."""
    p.add_argument("--tool", help="this tool must be called")
    p.add_argument("--no-tool", action="store_true")
    p.add_argument("--by-code", action="store_true", help="the code must answer, not the model")
    p.add_argument("--answer", metavar="RE", help="the answer must hold this")
    p.add_argument("--not-answer", metavar="RE", help="the answer must not hold this")
    p.add_argument("--question", action=argparse.BooleanOptionalAction, help="it must (not) ask")
    p.add_argument("--longest", type=int, metavar="N", help="at most so many characters")


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    s = p.add_subparsers(dest="command", required=True)
    s.add_parser("refresh").set_defaults(do=refresh)
    r = s.add_parser("run")
    r.add_argument("--label", help="what was changed, for the diary of the versions")
    r.add_argument("--short", action="store_true")
    r.add_argument("--reps", type=int)
    r.add_argument("--set", action="append", metavar="NAME=VALUE", help="another value of a setting of .env, for this run only")
    r.add_argument("--only", help="the ids of a few talks or tasks, for a look; no snapshot is kept")
    r.add_argument("--against", help="a part of the name of the snapshot to compare with (the last one)")
    r.add_argument("--no-blame", action="store_true", help="after a red light do not look for the part that is to blame")
    r.set_defaults(do=run)
    b = s.add_parser("blame", help="after a red light: which part of the request it comes from")
    b.add_argument("new", nargs="?", help="a part of the name of the snapshot (the newest)")
    b.add_argument("--against", help="the snapshot it was compared with (the last one before it)")
    b.add_argument("--quick", action="store_true", help="only the parts that have changed, when one of them explains the light")
    b.set_defaults(do=blame_command)
    c = s.add_parser("compare")
    c.add_argument("old")
    c.add_argument("new")
    c.set_defaults(do=lambda a: report(find(a.new), find(a.old)))
    y = s.add_parser("try", help="another text of the prompt or a note, before the code is touched")
    y.add_argument("file", nargs="*", help="sections of the prompt with their headings, or a new note ([Note for the answer...); each file is a variant")
    y.add_argument("--write", metavar="FILE", help="only write the prompt as it is now into a file, to be edited")
    y.add_argument("--whole", action="append", metavar="FILE", help="a prompt with other headings, in the place of the whole fixed prompt")
    y.add_argument("--replace", action="append", nargs=2, metavar=("OLD", "NEW"), help="other words, wherever the code wrote the old ones (not in the conversation)")
    y.add_argument("--snapshot", help="whose requests (the newest exam)")
    y.add_argument("--only", help="the ids of talks, replies or tasks")
    y.add_argument("--quick", action="store_true", help="24 replies of the talks, not all: sees only a large difference")
    y.add_argument("--reps", type=int, default=2)
    y.add_argument("--pairs", type=int, default=10, help="messages on the blind sheet")
    y.set_defaults(do=try_text)
    k = s.add_parser("sheet", help="what the choices on the newest blind sheet were for: 1A 2B 3=")
    k.add_argument("choices", nargs="+")
    k.set_defaults(do=open_sheet)
    e = s.add_parser("case", help="the bad answers: a list, `case add`, `case change`")
    e.set_defaults(do=list_cases)
    e = e.add_subparsers(dest="what")
    a = e.add_parser("add", help="a bad answer of the living chat becomes a question of the exam")
    a.add_argument("answer_words", metavar="ANSWER", help="a piece of her answer, or its id")
    a.add_argument("--why", required=True, help="what was wrong, in his words")
    add_expect(a)
    a.set_defaults(do=add_case)
    a = e.add_parser("change", help="what was wrong, or the check, of a case that is in the list")
    a.add_argument("id")
    a.add_argument("--why")
    a.add_argument("--drop", action="store_true", help="it is not asked any more")
    add_expect(a)
    a.set_defaults(do=change_case)
    s.add_parser("list").set_defaults(do=lambda _: [print(q.name, json.loads((q / "meta.json").read_text(encoding="utf-8"))["label"]) for q in snapshots()])
    t = s.add_parser("tics")
    t.add_argument("--answers", type=int, default=40, help="how many of the newest answers are compared with all before them")
    t.add_argument("--until", metavar="YYYY-MM-DD", help="as it was on that day")
    t.set_defaults(do=living_tics)
    args = p.parse_args()
    try:
        args.do(args)
    except (tryout.Wrong, cases.Wrong) as err:
        die(str(err))


if __name__ == "__main__":
    main()
