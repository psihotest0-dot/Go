"""The bad answers as questions of the exam (P174 part 5). See README.md.

An answer with a 👎, or one the person pointed at, is asked again in every exam with the conversation it
had, so that a mistake once repaired does not come back unseen. A case holds what was said, what was
wrong in his words and, when it can be put so, a check of the kind the tasks have ("expect").

What a case says depends on what it did before, not only on this exam:

    returned    right once in every repetition, now wrong in every one: a red light
    sometimes   right once in every repetition, now wrong in some of them: a yellow one
    open        wrong, and never yet right: known, so it is told and is no light
    good        right in every repetition
    eye         nothing to check it by: the old and the new answer are shown

Nothing here knows the server, the database or the model; exam.py gives the rows.
"""
import json
import re

RETURNED, SOMETIMES, OPEN, GOOD, EYE = "returned", "sometimes", "open", "good", "eye"
WORDS = {RETURNED: "върна се", SOMETIMES: "понякога се връща", OPEN: "още не е поправен", GOOD: "наред", EYE: "за окото"}
# So many right answers, with no wrong one, say that the mistake is gone.
ENOUGH = 2
# The history a turn is asked with is shorter than this.
TALK_BEFORE = 80
THUMB = "👎 без обяснение"


class Wrong(Exception):
    """The case cannot be taken; the words are for the person."""


def read(path):
    return json.loads(path.read_text(encoding="utf-8")) if path.exists() else []


def write(path, cases):
    path.parent.mkdir(parents=True, exist_ok=True)
    new = path.with_suffix(".new")
    new.write_text(json.dumps(cases, ensure_ascii=False, indent=1), encoding="utf-8")
    new.replace(path)


def asked(cases):
    return [c for c in cases if not c.get("dropped")]


def next_id(cases):
    """X1, X2, ... A number is never given twice, also after its case was dropped: old snapshots hold it."""
    return f"X{max((int(c['id'][1:]) for c in cases), default=0) + 1}"


def picked(answers, words):
    """The one answer of the living chat that words name: a piece of it, or its id."""
    words = " ".join(words.split())
    if not words:
        raise Wrong("кажи кой отговор: парче от него или номера му")
    hits = [a for a in answers if a["answer_id"] == words or words.lower() in " ".join(a["bad"].split()).lower()]
    if not hits:
        raise Wrong(f"няма неин отговор с „{words}“")
    if len(hits) > 1:
        newest = "\n".join(f"  {a['at'][:16]}  {a['answer_id']}  {' '.join(a['bad'].split())[:80]}" for a in hits[-6:])
        raise Wrong(f"{len(hits)} нейни отговора съдържат „{words}“; дай повече думи или номера:\n{newest}")
    return hits[0]


def made(answer, talk, cases, why, expect, today, check):
    """A new case. A check that finds nothing wrong in the bad answer itself would never see the mistake: refused.
    Returns the case and the parts of the check nobody could try (no passport of that answer)."""
    if any(c["answer_id"] == answer["answer_id"] for c in cases):
        raise Wrong("този отговор вече е в списъка")
    if not answer["q"]:
        raise Wrong("преди този отговор няма твое съобщение, няма какво да се зададе пак")
    case = {"id": next_id(cases), "why": why, "expect": expect, "added": today, "talk": talk,
            **{k: answer[k] for k in ("answer_id", "session", "at", "q", "bad")}}
    return case, tried(case, answer.get("way"), check)


def tried(case, way, check):
    """The check on the bad answer: an error when it passes, else the parts of it that could not be tried."""
    expect = case["expect"]
    if not expect:
        return []
    blind = [k for k in ("tool", "no_tool", "by_code") if k in expect] if way is None else []
    known = {k: v for k, v in expect.items() if k not in blind}
    way = way or {}
    row = {"answer": case["bad"], "tools": [{"name": t["name"]} for t in way.get("tools") or []], "rounds": len(way.get("rounds") or [])}
    if known and not check({"expect": known}, row):
        raise Wrong("проверката намира лошия отговор за добър, значи няма да хване грешката: " + json.dumps(known, ensure_ascii=False))
    return blind


def with_thumbs(cases, thumbs, today):
    """The answers with a 👎 that are not in the list yet, as cases without a check. One dropped by hand stays out."""
    known, out = {c["answer_id"] for c in cases}, []
    for answer, talk in thumbs:
        if answer["answer_id"] in known or not answer["q"]:
            continue
        case, _ = made(answer, talk, cases + out, THUMB, {}, today, None)
        out.append(case)
    return out


def of_case(case, answers, check):
    """The answers to a case in one snapshot, each with what is wrong by the check of today. An answer that did not come says nothing."""
    return [check(case, a) for a in answers if a["id"] == case["id"] and a["kind"] == "case" and not a["error"]]


def was_good(case, snapshots, check):
    """The oldest snapshot where every repetition was right, enough of them; "" for none."""
    for name, answers in snapshots:
        found = of_case(case, answers, check)
        if len(found) >= ENOUGH and not any(found):
            return name
    return ""


def state(case, answers, snapshots, check):
    """(what the case says in this exam, how many were wrong, of how many, where it was good before)."""
    found = of_case(case, answers, check)
    bad, good = sum(map(bool, found)), was_good(case, snapshots, check)
    if not case["expect"]:
        return EYE, 0, len(found), ""
    if not bad:
        return GOOD, 0, len(found), good
    if not good:
        return OPEN, bad, len(found), ""
    # One answer, as in the short exam, is not enough to say that it is back.
    return (RETURNED if bad == len(found) >= ENOUGH else SOMETIMES), bad, len(found), good


def report(cases, answers, snapshots, check):
    """The lines of the report: (red, yellow, body)."""
    red, yellow, body = [], [], []
    for case in cases:
        mine = [a for a in answers if a["id"] == case["id"] and a["kind"] == "case" and not a["error"]]
        if not mine:
            continue
        what, bad, of, good = state(case, answers, snapshots, check)
        name = f"{case['id']} „{one_line(case['q'], 60)}“"
        count = f" ({bad} от {of} грешни)" if bad else f" ({of} от {of} верни)" if what == GOOD else ""
        body.append(f"- **{name}**: {WORDS[what]}{count}. Беше: {case['why']}" + (" *(нов: вече не се случва)*" if what == GOOD and not good and of >= ENOUGH else ""))
        if what in (RETURNED, SOMETIMES):
            (red if what == RETURNED else yellow).append(f"{name}: лошият отговор {WORDS[what]}, {bad} от {of} (беше наред в {good}): {case['why']}")
        if what in (RETURNED, SOMETIMES, OPEN, EYE):
            shown = next((a for a in mine if check(case, a)), mine[0])
            body += ["", "  > тогава: " + one_line(case["bad"], 700), "", "  > сега: " + one_line(shown["answer"], 700), ""]
    return red, yellow, ["", "## Лошите отговори, питани пак", "", *body] if body else []


def one_line(text, limit):
    text = " ".join(text.split())
    return text if len(text) <= limit else text[:limit - 1] + "…"


def listing(cases, answers, snapshots, check):
    """The list for the eye of a person: what each case is and what it did in the newest exam."""
    out = []
    for case in asked(cases):
        what, bad, of, _ = state(case, answers, snapshots, check)
        said = "още не е питан" if not of else WORDS[what] + (f" ({bad} от {of} грешни)" if bad else "")
        out += [f"{case['id']}  {case['at'][:10]}  „{one_line(case['q'], 70)}“", f"     беше: {case['why']}; {said}",
                f"     проверка: {json.dumps(case['expect'], ensure_ascii=False) if case['expect'] else 'няма – кажи какво не беше наред (exam.py case change X1 …)'}"]
    return "\n".join(out) or "Няма лоши отговори в списъка."


def expect_of(args):
    """The check of the command line, in the words of the tasks."""
    out = {k: getattr(args, k) for k in ("tool", "answer", "not_answer", "longest") if getattr(args, k) is not None}
    out |= {k: True for k in ("no_tool", "by_code") if getattr(args, k)}
    if args.question is not None:
        out["question"] = args.question
    for k in ("answer", "not_answer"):
        if k in out:
            try:
                re.compile(out[k])
            except re.error as err:
                raise Wrong(f"/{out[k]}/ не е правилен израз: {err}") from err
    if "tool" in out and "no_tool" in out:
        raise Wrong("или --tool, или --no-tool")
    return out
