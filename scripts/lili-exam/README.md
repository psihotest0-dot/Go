# The exam of Lili (P174, "the looking glass")

The same real messages are asked again after a change, and the answers are compared with the ones
before it. A change is measured not only for what it was made for, but for what it moved on the side.

```powershell
py -X utf8 scripts\lili-exam\exam.py run --label "what was changed"     # the whole exam, ~17 min
py -X utf8 scripts\lili-exam\exam.py run --short --label "..."          # ~3 min, for a small change
py -X utf8 scripts\lili-exam\exam.py run --only A,T3                    # a look at a few messages, no snapshot
py -X utf8 scripts\lili-exam\exam.py run --set THINK_AHEAD_ENABLED=false --label "..."
py -X utf8 scripts\lili-exam\exam.py compare OLD NEW                    # a part of the names is enough
py -X utf8 scripts\lili-exam\exam.py blame                              # after a red light: which part it comes from
py -X utf8 scripts\lili-exam\exam.py try new_rules.txt                  # another text of the prompt, before the code is touched
py -X utf8 scripts\lili-exam\exam.py case                               # the bad answers of the living chat, and what became of each
py -X utf8 scripts\lili-exam\exam.py list
py -X utf8 scripts\lili-exam\exam.py refresh                            # a new frozen copy (~2 min)
```

## How it works

* **The server itself is asked**, built from the working copy (changes not committed too), over `/chat/stream`.
  Nothing of its steps is written again here, so the exam cannot drift away from the code.
* **Next to the live one, never through it.** Its own database (the container `lili-exam-db`, port 5433, stopped
  after the run), port (8099), log and folder of files; no Telegram token, no paid model, no Oracle. The live
  database is only read, and only by `refresh`.
  The container is made from the image of the live database. After a new major version of PostgreSQL it must be
  made again (dump, a new volume, restore), because the migrations of the live one are run over the copy too.
* **A frozen copy.** Every exam starts from the same memories and history, and each conversation from a reset:
  a difference comes from the code, the settings, the prompts or the model, not from what he told her since.
  `refresh` makes a new copy; the first exam after it is a new beginning (the report says so).
* **The clock is the one of the message.** "Добро утро" is asked in the morning of its day. The server is built
  with `go build -overlay`: `exam_clock.go.txt` and `time.Now()` -> `promptClock()` in the packages `agent` and
  `agent/codeanswers`; the database gets its own `now()` (`db.sql`). Nothing of the repository is changed.
  The reminders the agent reads live in the hour of the message too, and so does what sends them (by the real clock
  a reminder of the frozen day was sent and gone in the middle of a question); what the package of the bills takes
  for "today" is the real day.
* **A proxy before the local model** writes down every request: the notes next to the message, the short
  yes/no calls, the tools, the rounds, the time. The internet is canned (the proxy answers
  `web_search`); for some questions its results do not hold what is asked, and she must say so.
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
* `cases.json` - the bad answers (`exam.py case`): the message, her answer, what was wrong, the check, how each exam went.
* `snapshots/<time>_<commit>` (`+`: changes not committed) - `answers.json`, `meta.json`, `requests.json.gz` (what the model
  got, word for word), `report_vs_….md`, `blame_vs_….md`, `changes.diff`.
* `versions.md` - the diary of the versions: a line for each exam, what was changed and what came out.

`meta.json` holds what answered: the commit, every setting of `.env` (a secret only as "(set)"), a print of each
prompt and of the files of `PROMPTS_DIR` that take their place, the model with its options, the copy, the list.

## A bad answer becomes a question

An answer he marks with 👎, or shows as bad, is asked again in every whole exam, so that the same mistake does not come back
unseen. A new 👎 enters by itself when an exam begins; the others are added by her words:

```powershell
py -X utf8 scripts\lili-exam\exam.py case add "a piece of her answer" --why "what was wrong" --answer "regex it must have"
py -X utf8 scripts\lili-exam\exam.py case change X2 --not-answer "не намирам"    # another check; --drop takes the question out
py -X utf8 scripts\lili-exam\exam.py run --only X1,X2                          # only these, three times each
```

The checks: `--tool`, `--no-tool`, `--by-code`, `--answer RE`, `--not-answer RE`, `--question`, `--no-question`, `--longest N`.
**A check that finds nothing wrong in the bad answer itself is refused**: it would always be green. Without a check the answers
are only printed to be read ("eye").

Each is asked three times (once in the short exam), with the real conversation before it, on a server of its own in each round.

* 🔴 *returned*: it was right in every repetition of an earlier exam (two at least), and now it is wrong in all of them.
* 🟡 *sometimes*: it was right, and now it is wrong in some.
* *open*: it has never been right. Known, so it gives no light; it is in the list until it is mended.

A 👎 says that something was bad, not what; and 👍 is no proof of the opposite (on 2026-12-21 one stood under an untrue
answer). They live in `cases.json`, apart from `exam.json`: a new one does not make the next exam a new beginning.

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

## Who is to blame

A red light says that something changed, not what did it. After a red exam `blame.py` looks for it by itself (`--no-blame`: not
now; `exam.py blame [NEW] [--against OLD]`: later). The replies behind the light are asked again, straight to the local model,
with one part of the request changed at a time: a section of the prompt, what was found for the message, the history, a note.

* **"както преди" (as before)**: the part as it was in the older snapshot. If the light goes back, the change of this part is
  the cause. A note that is no longer there is put back too: taking parts out would never find it.
* **"без" (without)**: the part is taken out. If it was there before as well, it only feeds the thing. `blame --quick`
  leaves these out when a changed part explains the light: it is shorter and does not say what feeds it.

Her own earlier replies ("историята") are always different in two exams, because they come from the same change. When putting
the old ones back helps, the report says that it **piles up** through them ("натрупва се"), not that they began it.

1. *Did it happen at all?* Up to 12 replies are asked again as they are now and as they were, at least 24 answers for each light. When these do
   not differ by z ≥ 2.0 any more, the light was chance, or it is not in the request, and nobody is blamed.
2. *A first try* of every change, once each. It only chooses: at most 3 suspects for a light, 5 together.
3. *The deciding try*: the suspects with at least 24 fresh answers for each light, against all the answers of the unchanged request. 🔴 z ≥ 2.6,
   🟡 z ≥ 2.0. The best of a dozen first tries always looks better than it is, so the first answers decide nothing.

What it cannot see: a part that is in too few of these replies (the report names it), an answer the code wrote itself (its way is
in the passport), an error of the server, and what works only over several replies - each reply is asked with the history it had.
Snapshots older than 2026-12-21 16:00 hold no requests: against them only "without" is possible. While it runs, both slots of
the local model are busy, as in an exam.

## Another text, tried before the code is touched

```powershell
py -X utf8 scripts\lili-exam\exam.py try --write new.txt                 # the fixed prompt as it is now, to be edited
py -X utf8 scripts\lili-exam\exam.py try new.txt other.txt               # each file is a variant against today's text
py -X utf8 scripts\lili-exam\exam.py try --whole prompt.txt              # a prompt with other headings, in the place of the whole one
py -X utf8 scripts\lili-exam\exam.py try --replace "old words" "new words"  # one expression of the prompt or of a note
py -X utf8 scripts\lili-exam\exam.py sheet 1A 2B 3=                      # what the choices on the blind sheet were for
```

The kept requests of the newest exam are asked again as they are and with the new text: every reply of the talks, twice
(`--reps`, `--only`; `--quick`: 24 of them, which shows only a large difference), and the tasks that need a tool. The code
forces the tool of what it recognises, so these are asked without that, as when it does not, and as the first message of a
conversation: after a long talk Gemma hardly calls a tool by herself (1 of 14 on 2026-12-21), which is why the code does it. A file holds one or more sections with
their headings (`REPLY RULES …`); a section that is not in it stays as it is. A file that begins with `[Note for the answer`
is a new note after the message. What he and she said is never changed.

It writes into `tries/<time>`: `report.md` (the counts of the exam side by side, new repeated expressions, the tools),
`sheet.md` (a blind sheet: the same message, the answers in a mixed order), `key.json` and the texts.

These are single replies over the old history: they show the direction, and less than the whole size of it (the first real try,
2026-12-21: the old ending rule took the questions from 58 to 31 %, "Надявам се" only from 21 to 31 %, and from 13 to 55 % in
the whole exam). A tic grows through her own replies, and several notes come from the code, so
the words that win here still go through the whole exam before they are turned on.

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

`py -X utf8 scripts\lili-exam\test_exam.py`, `test_blame.py`, `test_tryout.py`, `test_cases.py` and `test_tics.py` run the tests; no model and no server.
