# The exam of Lili (P174, "the looking glass")

The same real messages are asked again after a change, and the answers are compared with the ones
before it. A change is measured not only for what it was made for, but for what it moved on the side.

```powershell
py -X utf8 scripts\lili-exam\exam.py run --label "what was changed"     # the whole exam, ~17 min
py -X utf8 scripts\lili-exam\exam.py run --short --label "..."          # ~3 min, for a small change
py -X utf8 scripts\lili-exam\exam.py run --only A,T3                    # a look at a few messages, no snapshot
py -X utf8 scripts\lili-exam\exam.py run --set THINK_AHEAD_ENABLED=false --label "..."
py -X utf8 scripts\lili-exam\exam.py compare OLD NEW                    # a part of the names is enough
py -X utf8 scripts\lili-exam\exam.py list
py -X utf8 scripts\lili-exam\exam.py refresh                            # a new frozen copy (~2 min)
```

## How it works

* **The server itself is asked**, built from the working copy (changes not committed too), over `/chat/stream`.
  Nothing of its steps is written again here, so the exam cannot drift away from the code.
* **Next to the live one, never through it.** Its own database (the container `lili-exam-db`, port 5433, stopped
  after the run), port (8099), log and folder of files; no Telegram token, no paid model, no Oracle. The live
  database is only read, and only by `refresh`.
* **A frozen copy.** Every exam starts from the same memories and history, and each conversation from a reset:
  a difference comes from the code, the settings, the prompts or the model, not from what he told her since.
  `refresh` makes a new copy; the first exam after it is a new beginning (the report says so).
* **The clock is the one of the message.** "Добро утро" is asked in the morning of its day. The server is built
  with `go build -overlay`: `exam_clock.go.txt` and `time.Now()` -> `promptClock()` in package `agent`; the
  database gets its own `now()` (`db.sql`). Nothing of the repository is changed. What the packages of the
  reminders and the bills take for "today" is the real day.
* **A proxy before the local model** writes down every request: the notes next to the message, the short
  yes/no calls, the tools, the rounds, the time. The internet is canned (the proxy answers `web_search`).
* **Talks are replayed with her NEW replies** in the history (a tic feeds itself through it). A message marked
  `fixed` keeps the real answer. Tasks are asked alone and say what must happen (`expect`).

Where it differs from the live server: a library question is answered by the local model (live it may go to the
paid one), the internet is canned, and nobody else asks the model at the same time.

## The files

Private, in `LILI_EXAM_HOME` (by default `~/go-monolith-backups/lili-exam`), never in the repository:

* `exam.json` - which messages: `{"user": "<uuid>", "talks": [...], "tasks": [...]}`.
  * a talk: `{"id": "A", "session": "...", "from": "2026-12-21 09:00", "to": "2026-12-21 10:50", "fixed": ["the start of a message"], "kind": "low", "short": true}`;
    `kind` is `talk` (the default) or `low` (he complains or is sad: counted apart).
  * a task: `{"id": "T1", "session": "...", "at": "2026-12-21 10:50", "before": [], "q": "Какво можеш?", "expect": {"by_code": true}, "short": true}`;
    `expect`: `tool`, `no_tool`, `by_code`, `answer` and `not_answer` (regular expressions).
* `snapshots/<time>_<commit>` (`+`: changes not committed) - `answers.json`, `meta.json`, `report_vs_….md`, `changes.diff`.
* `versions.md` - the diary of the versions: a line for each exam, what was changed and what came out.

`meta.json` holds what answered: the commit, every setting of `.env` (a secret only as "(set)"), a print of each
prompt and of the files of `PROMPTS_DIR` that take their place, the model with its options, the copy, the list.

## When a light is red

Written on 2026-12-21, before the first exam. She never answers twice the same, so a difference counts only when it
is larger than chance: the distance of two shares (or of two mean lengths) in standard errors, z.

* 🔴 z ≥ 2.6 for a share or the length; an error, an empty answer, a looped text; a task wrong in every repetition.
* 🟡 z ≥ 2.0; a task wrong in one repetition; another tool in every repetition; a median time 1.5 times longer;
  another frozen copy.

The first three exams (2026-12-21) say whether it can be believed: the same code twice gave no light at all (questions 59 % and
63 %, "Надявам се" 15 % and 16 %, the length 382 and 383; "Има нещо" moves the most, 27 % and 18 %), and with
`--set CURIOUS_REPLIES_ENABLED=false` four shares went red, each the way P173 had been measured by hand. An exam with
`--set` is a trial: the next one is not compared with it.

The short exam has 17 replies of a talk: it finds an error, a broken task or a very large shift, not a small drift.
Before something large is turned on, run the whole one.

A light says "look here", not "bad": a change that was wanted is red too. With about ten shares compared at once one
yellow by chance in every two or three exams is expected. The replies of a talk feed each other, so the real chance of
a false light is higher than the formula's: two exams of the same code show how much (see the diary).

## The hunter of tics

The table of the report counts six phrases somebody already noticed. `tics.py` finds the others: the expressions that stand
in many more of the new answers than of the ones before them. Pure counting, no model. Every report has its part "Какво
повтаря (намерено без списък)" (a new expression is a yellow light), and the living chat is asked with

```powershell
py -X utf8 scripts\lili-exam\exam.py tics                       # the newest 40 answers of plain talk against all before
py -X utf8 scripts\lili-exam\exam.py tics --until 2026-12-05    # as it was on that day
```

It only reads the live database. It tells what she has begun to repeat (with the share in every 40 answers so far), the single
words that became frequent (often only the subject of the talk), what she says often but always did, and what is fading.
What he himself wrote in the day before an answer is not counted as hers.

An expression is told when it stands in at least 5 answers and 12 % of the new ones and has risen by 3.5 standard errors: the
bar is high, because thousands of expressions are compared at once. How it was checked (2026-12-21, on 261 real answers):

* with the answers shuffled, so that nothing had changed, 40 hunts named 0.2 expressions each;
* two exams of the same code: nothing; P173 switched off: one, "надявам се" (16 → 46 %), the right one;
* asked about the past it would have named "надявам се" on 5 December and "има нещо" on 13 December; the owner felt it on the 21st.

`py -X utf8 scripts\lili-exam\test_exam.py` and `test_tics.py` run the tests of the counting.
