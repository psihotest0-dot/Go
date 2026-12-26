"""Which part of the request is to blame for a red light of the exam (P174 part 4). See README.md.

The model answers a request, and a request is made of parts: the sections of the prompt, the things
found for the message, the history, the notes next to the message. The replies that went wrong are asked
again, straight to the local model, each time with one part changed:

    without     the part is taken out;
    as before   the part is as it was in the older snapshot - also one that is no longer there: a note
                that was switched off can be to blame too, and taking parts out would never find it.

First everything new and everything old are asked again. When they do not differ any more, the light was
chance and nobody is blamed. Then each part is tried a little, and the few that moved the light most are
tried again with fresh answers; only the fresh ones decide, because the best of a dozen tries always
looks better than it is.

Nothing here knows the server or the database; exam.py gives the requests and the lights.
"""
import json
import math
import re
import threading
from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass, field

# The sections of the prompts by how they begin: the name, and whether it may be taken out. What is always
# there (who she is, the rules) is only compared with how it was. test_blame.py reads the templates, so a
# new section without a line here fails.
SECTIONS = [
    ("CHARACTER", "характерът (промпт)", False),
    ("IDENTITY & GENDER", "коя е (промпт)", False),
    ("COMMUNICATION STYLE", "стилът (промпт)", False),
    ("BEHAVIOR & TOOLS", "поведение и инструменти (промпт)", False),
    ("BOUNDARIES", "границите (промпт)", False),
    ("### Как говорим ние двамата", "бележките за тона", True),
    ("### Моят дневник", "дневникът", True),
    ("### Базови профилни факти", "профилът", True),
    ("Current date", "часът", False),  # the hour too, until 26.12.2026; since then it stands under the message (HOUR)
    ("### Обобщение на предишни съобщения", "резюмето на разговора", True),
    ("### Лична памет за потребителя", "намерените спомени", True),
    ("### Идеи и прозрения от книгите", "резюметата на книги", True),
    ("### Attached files of this conversation", "прикачените файлове", True),
    ("REPLY RULES", "правилата за отговора (промпт)", False),
    ("ЗАДЪЛЖИТЕЛНИ ГЛОБАЛНИ ПРАВИЛА", "глобалните правила", True),
]
SECTION = re.compile("(?m)^(?=" + "|".join(re.escape(start) for start, _, _ in SECTIONS) + ")")
NOTE = re.compile(r"(?:\n\n|^)(?=\[(?:Note for the |For the assistant, |Plan of the task|Time now, not from the user))")
HOUR = "[Time now, not from the user"  # under every message, as the date is in every prompt: no note to be taken out

# Where a part stands in the request, in the order of the request.
SYSTEM, HISTORY, CONTEXT, MESSAGE, TAIL, REQUEST = range(6)


@dataclass(frozen=True)
class Part:
    name: str
    where: int
    value: object  # a text, or a list of messages, or the request without its messages
    removable: bool = False


def parts_of(request, name_of_note):
    """The parts of a request; whole() of them is the request again."""
    messages = request["messages"]
    last = max(i for i, m in enumerate(messages) if m["role"] == "user")
    first = 1 if messages[0]["role"] == "system" else 0
    context = last - 1 if last > first and messages[last - 1]["role"] == "system" else last
    out = []
    if first:
        out += sections(messages[0]["content"], SYSTEM)
    out.append(Part("историята", HISTORY, messages[first:context], removable=context > first))
    if context < last:
        out += sections(messages[context]["content"], CONTEXT)
    text = messages[last]["content"]
    if isinstance(text, str):
        starts = [m.start() for m in NOTE.finditer(text)] + [len(text)]
        out.append(Part("съобщението", MESSAGE, text[:starts[0]]))
        for a, b in zip(starts, starts[1:]):
            if text[a:b].lstrip().startswith(HOUR):
                add(out, Part("часът", MESSAGE, text[a:b]))
            else:
                add(out, Part(f"бележка „{name_of_note(text[a:b])}“", MESSAGE, text[a:b], removable=True))
    else:  # a picture is part of the message
        out.append(Part("съобщението", MESSAGE, text))
    out.append(Part("инструментите в този отговор", TAIL, messages[last + 1:]))
    out.append(Part("настройките на заявката", REQUEST, {k: v for k, v in request.items() if k != "messages"}))
    return out


def sections(text, where):
    starts = [m.start() for m in SECTION.finditer(text)] + [len(text)]
    out = [Part("началото (промпт)" if where == SYSTEM else "увод", where, text[:starts[0]])] if starts[0] else []
    for a, b in zip(starts, starts[1:]):
        _, name, removable = next(s for s in SECTIONS if text.startswith(s[0], a))
        add(out, Part(name, where, text[a:b], removable))
    return out


def add(out, part):
    """Two parts of one name are one part (a heading inside an attached file, two notes of a kind)."""
    if out and out[-1].name == part.name and out[-1].where == part.where:
        out[-1] = Part(part.name, part.where, out[-1].value + part.value, part.removable)
    elif any(p.name == part.name and p.where == part.where for p in out):
        out[-1] = Part(out[-1].name, out[-1].where, out[-1].value + part.value, out[-1].removable)
    else:
        out.append(part)


def whole(parts):
    def text(where):
        return "".join(p.value for p in parts if p.where == where)

    def one(where):
        return next((p.value for p in parts if p.where == where), [])
    messages = []
    if system := text(SYSTEM):
        messages.append({"role": "system", "content": system})
    messages += one(HISTORY)
    # An introduction to nothing is not sent.
    if any(p.where == CONTEXT and p.name != "увод" for p in parts):
        messages.append({"role": "system", "content": text(CONTEXT)})
    said = [p.value for p in parts if p.where == MESSAGE]
    messages.append({"role": "user", "content": "".join(said) if isinstance(said[0], str) else said[0]})
    return {**next(p.value for p in parts if p.where == REQUEST), "messages": messages + one(TAIL)}


def without(parts, name, where):
    return [p for p in parts if (p.name, p.where) != (name, where)]


def as_before(parts, old, name, where):
    """The parts with one of them as it was in old: put back, put in its old place, or gone."""
    was = next((p for p in old if (p.name, p.where) == (name, where)), None)
    if was is None:
        return without(parts, name, where)
    if any((p.name, p.where) == (name, where) for p in parts):
        return [was if (p.name, p.where) == (name, where) else p for p in parts]
    before = [p.name for p in old[:old.index(was)] if p.where == where]
    at = next((i for i, p in enumerate(parts) if p.where >= where), len(parts))
    for i, p in enumerate(parts):
        if p.where == where and p.name in before:
            at = i + 1
    return parts[:at] + [was] + parts[at:]


# ---------------------------------------------------------------- the lights and the numbers


@dataclass
class Light:
    """One thing that went red, and how it is seen in an answer."""
    name: str
    judge: object  # (text, tools) -> True/False, a number, or None: this answer says nothing about it
    up: bool  # it rose (or: it is wrong now)
    bad: list  # the replies it is seen in, (id, repetition), the clearest first
    first_round: bool = False  # asked at the first request of the turn (a tool), not at the one that wrote the text
    is_share: bool = True


def z_of(a, b):
    """The distance of the means of two lists of answers, in standard errors."""
    if not a or not b:
        return 0.0
    ma, mb = sum(a) / len(a), sum(b) / len(b)
    if all(isinstance(x, bool) for x in a + b):
        p = (sum(a) + sum(b)) / (len(a) + len(b))
        se = math.sqrt(p * (1 - p) * (1 / len(a) + 1 / len(b)))
    elif len(a) < 2 or len(b) < 2:
        return 0.0
    else:
        se = math.sqrt(sum((x - ma) ** 2 for x in a) / (len(a) - 1) / len(a) + sum((x - mb) ** 2 for x in b) / (len(b) - 1) / len(b))
    return (mb - ma) / se if se else 0.0


def pick(lights, limit):
    """The replies to ask again: every light gets its share, a reply that shows several lights goes first."""
    chosen, seen_in = [], {}
    for light in lights:
        for case in light.bad:
            seen_in.setdefault((light.first_round, *case), set()).add(light.name)
    while len(chosen) < limit:
        def covered(light):
            return sum(light.name in seen_in[c] for c in chosen)
        for light in sorted(lights, key=covered):
            left = [(light.first_round, *c) for c in light.bad if (light.first_round, *c) not in chosen]
            if left:
                ids = [c[1] for c in chosen]
                chosen.append(min(left, key=lambda c: (ids.count(c[1]), -len(seen_in[c]), left.index(c))))
                break
        else:
            break
    return chosen


# ---------------------------------------------------------------- the trying

CASES, SCREEN, CONFIRM = 12, 12, 24  # replies asked again; answers of a part in the first try, and in the deciding one
SUSPECTS, SUSPECTS_IN_ALL = 3, 5  # how many parts are tried again, for a light and together
SURE, LIKELY = 2.6, 2.0  # standard errors, as the lights of the exam
WORTH = 0.2  # of the difference: a part that brings less of it back is not tried again
WORKERS = 2  # the slots of the local model
NEW, OLD = ("new", "", -1), ("old", "", -1)


@dataclass
class Trial:
    """The answers of one variant: case -> [(text, tools)]."""
    answers: dict = field(default_factory=dict)

    def seen(self, light, cases):
        out = []
        for c in cases:
            for text, tools in self.answers.get(c, []):
                value = light.judge(text, tools)
                if value is not None:
                    out.append(value)
        return out


def ask_all(jobs, ask, say):
    """jobs: (case, variant, request, times). The variants of one case go one after another, so that the
    model reads their common beginning once; two cases go at the same time."""
    by_case, out, lock, done = {}, {}, threading.Lock(), [0]
    for case, variant, request, times in jobs:
        by_case.setdefault(case, []).append((variant, request, times))
    total = sum(j[3] for j in jobs)

    def one_case(case):
        for variant, request, times in sorted(by_case[case], key=lambda j: -j[0][2]):
            for _ in range(times):
                answer = ask(request)
                with lock:
                    out.setdefault(variant, Trial()).answers.setdefault(case, []).append(answer)
                    done[0] += 1
                    if done[0] % 24 == 0 or done[0] == total:
                        say(f"  {done[0]} от {total}")
    with ThreadPoolExecutor(WORKERS) as pool:
        list(pool.map(one_case, by_case))
    return out


def times_for(cases, answers, lights=()):
    """How many times each reply is asked, so that every light gets that many answers from its own replies."""
    fewest = min([len(cases_of(light, cases)) for light in lights] or [len(cases)])
    return max(1, math.ceil(answers / fewest))


def variants_of(new, old, cases, say):
    """Every part that can be changed: variant -> {case: request}. A part met in too few replies cannot be
    judged: it is told, not dropped in silence."""
    out, rare = {}, []
    for case in cases:
        now = new[case]
        same = whole(now)
        keys = {(p.name, p.where): None for p in now}
        changes = [("без", k, without(now, *k)) for k, p in zip(keys, now) if p.removable]
        if case in old:
            keys.update({(p.name, p.where): None for p in old[case]})
            # First "as before": a part that was not there before is taken out by both.
            changes = [("както преди", k, as_before(now, old[case], *k)) for k in keys if k != ("съобщението", MESSAGE)] + changes
        met = []
        for how, (name, where), parts in changes:
            request = whole(parts)
            if request != same and request not in met:
                met.append(request)
                out.setdefault((how, name, where), {})[case] = request
    least = min(3, len(cases))
    for variant in [v for v, requests in out.items() if len(requests) < least]:
        rare.append(f"{variant[0]} „{variant[1]}“ ({len(out.pop(variant))})")
    if rare:
        say("в твърде малко от отговорите, не се пробва: " + ", ".join(rare))
    return out, rare


@dataclass
class Finding:
    how: str
    name: str
    first: tuple  # (with everything, with this change), means of the first try
    fresh: tuple = None  # the same of the deciding try
    z: float = 0.0
    back: float = None  # the share of the difference that came back
    was_there: bool = False  # taken out, though the older snapshot had it too: it feeds the thing, it did not start it

    @property
    def piles_up(self):
        """Her own earlier replies: they come from the same change, and carry it from reply to reply."""
        return self.name == "историята" and self.how == "както преди"

    @property
    def sure(self):
        return self.fresh is not None and self.z >= SURE

    @property
    def likely(self):
        return self.fresh is not None and LIKELY <= self.z < SURE


@dataclass
class Verdict:
    light: Light
    cases: int
    now: float  # everything new, asked again
    before: float  # everything old, asked again; None without the old requests
    repeated: bool
    findings: list


def mean(values):
    return sum(values) / len(values) if values else None


def blame(lights, new, old, ask, say=print, quick=False):
    """lights: what is red. new, old: case -> parts, a case is (first round?, id, repetition). old may be empty.
    quick: when a changed part explains the light, do not try the parts that only feed it."""
    cases = [c for c in pick([light_with(light, new) for light in lights], CASES) if c in new]
    lights = [light for light in lights if any(cases_of(light, cases))]
    if not cases:
        return [], []

    say(f"питам пак {len(cases)} отговора, както са сега{' и както бяха преди' if old else ''} ...")
    times = times_for(cases, CONFIRM, lights)
    jobs = [(c, NEW, whole(new[c]), times) for c in cases] + [(c, OLD, whole(old[c]), times) for c in cases if c in old]
    tried = ask_all(jobs, ask, say)
    # The answers of the unchanged request, of every step: nothing is chosen by them, so they are kept together.
    unchanged = tried[NEW]
    verdicts = []
    for light in lights:
        mine = cases_of(light, cases)
        paired = [c for c in mine if c in old]
        now = unchanged.seen(light, paired or mine)
        before = tried[OLD].seen(light, paired) if paired else []
        repeated = not paired or sign(light) * z_of(before, now) >= LIKELY
        verdicts.append(Verdict(light, len(mine), mean(now), mean(before), repeated, []))
    open_ = [v for v in verdicts if v.repeated and v.now is not None]
    if not open_:
        return verdicts, []

    live = [c for c in cases if any(c in cases_of(v.light, cases) for v in open_)]
    variants, rare = variants_of(new, old, live, say)
    changed = {k: r for k, r in variants.items() if k[0] == "както преди"}
    others = {k: r for k, r in variants.items() if k not in changed}
    for group in ([variants] if not quick or not changed else [changed, others]):
        left = [v for v in open_ if not any(f.sure or f.likely for f in v.findings)]
        if group and left:
            try_group(group, left, [c for c in live if any(c in cases_of(v.light, live) for v in left)], new, old, unchanged, ask, say)
    return verdicts, rare


def try_group(variants, open_, live, new, old, unchanged, ask, say):
    """A first try of every variant, then the deciding one of those that moved a light most."""
    say(f"пробвам {len(variants)} промени, всяка поотделно ...")
    first = ask_all([(c, v, r, times_for(live, SCREEN)) for v, by_case in variants.items() for c, r in by_case.items() if c in live], ask, say)
    fresh_findings = {}
    for v in open_:
        mine_of = fresh_findings[v.light.name] = []
        for variant, trial in first.items():
            mine = [c for c in cases_of(v.light, live) if c in variants[variant]]
            a, b = unchanged.seen(v.light, mine), trial.seen(v.light, mine)
            if a and b:
                how, name, where = variant
                was_there = how == "без" and any(value(old.get(c), name, where) for c in mine)
                mine_of.append(Finding(how, name, (mean(a), mean(b)), back=share_back(v, mean(a), mean(b)), was_there=was_there))
        mine_of.sort(key=lambda f: -moved(v.light, f.first))
        v.findings += mine_of

    suspects = {}
    for rank in range(SUSPECTS):
        for v in open_:
            found = fresh_findings[v.light.name]
            if rank < len(found) and len(suspects) < SUSPECTS_IN_ALL:
                f = found[rank]
                if f.back is not None and f.back >= WORTH:
                    suspects[next(k for k in variants if (k[0], k[1]) == (f.how, f.name))] = None
    if suspects:
        say("заподозрени: " + ", ".join(f"{how} „{name}“" for how, name, _ in suspects) + "; питам ги с нови отговори ...")
        times = times_for(live, CONFIRM, [v.light for v in open_])
        jobs = [(c, NEW, whole(new[c]), times) for c in live] + [(c, v, r, times) for v in suspects for c, r in variants[v].items() if c in live]
        second = ask_all(jobs, ask, say)
        for case, answers in second[NEW].answers.items():
            unchanged.answers.setdefault(case, []).extend(answers)
        for v in open_:
            for f in fresh_findings[v.light.name]:
                variant = next((k for k in suspects if (k[0], k[1]) == (f.how, f.name)), None)
                if variant is None:
                    continue
                mine = [c for c in cases_of(v.light, live) if c in variants[variant]]
                a, b = unchanged.seen(v.light, mine), second[variant].seen(v.light, mine)
                if a and b:
                    f.fresh, f.z, f.back = (mean(a), mean(b)), -sign(v.light) * z_of(a, b), share_back(v, mean(a), mean(b))
    for v in open_:
        v.findings.sort(key=lambda f: (f.fresh is None, -f.z if f.fresh else -moved(v.light, f.first)))


def light_with(light, new):
    """The light with the replies the model wrote: what the code answered has no request."""
    return Light(light.name, light.judge, light.up, [c for c in light.bad if (light.first_round, *c) in new], light.first_round, light.is_share)


def cases_of(light, cases):
    return [c for c in cases if c[0] == light.first_round and (c[1], c[2]) in light.bad]


def sign(light):
    return 1 if light.up else -1


def moved(light, pair):
    """How far a change took the light back."""
    return sign(light) * (pair[0] - pair[1])


def share_back(verdict, now, changed):
    """How much of the difference between new and old the change brought back; without the old requests, of
    all there is."""
    back = moved(verdict.light, (now, changed))
    if verdict.before is None:
        whole_way = now if verdict.light.up else (1 - now if verdict.light.is_share else now)
    else:
        whole_way = moved(verdict.light, (verdict.now, verdict.before))
    return back / whole_way if whole_way > 0 else None


def value(parts, name, where):
    return next((p.value for p in parts or [] if (p.name, p.where) == (name, where)), None)


# ---------------------------------------------------------------- the words


def number(light, x):
    return "–" if x is None else f"{round(100 * x)} %" if light.is_share else f"{round(x)}"


def verdict_line(v):
    """One line for the top of the report."""
    if v.now is None:
        return f"**{v.light.name}** – при повторното питане нямаше какво да се прецени."
    if not v.repeated:
        return (f"**{v.light.name}** – разликата не се повтори ({number(v.light, v.before)} със старата заявка, {number(v.light, v.now)} с новата): "
                "случайност, или причината не е в това, което получава моделът.")
    piled = [f for f in v.findings if (f.sure or f.likely) and f.piles_up]
    changed = [f for f in v.findings if f.sure and not f.was_there and not f.piles_up]
    feeding = [f for f in v.findings if f.sure and f.was_there and not (piled and f.name == piled[0].name)]
    likely = [f for f in v.findings if f.likely and not f.was_there and not f.piles_up]

    def told(found):
        return ", ".join(f"{f.how} **„{f.name}“** ({number(v.light, f.fresh[0])} → {number(v.light, f.fresh[1])}{back(f)})" for f in found)
    through = f" Натрупва се през старите ѝ отговори ({number(v.light, piled[0].fresh[0])} → {number(v.light, piled[0].fresh[1])} с предишните{back(piled[0])})." if piled else ""
    fed = f" Подхранва го и нещо, което го имаше и преди: помага {told(feeding)}." if feeding else ""
    if changed:
        return f"**{v.light.name}** – оправя се {told(changed)}.{through}{fed}"
    if likely:
        return f"**{v.light.name}** – вероятно {told(likely)}; не е сигурно.{through}{fed}"
    if piled:
        return f"**{v.light.name}** –{through} Те са следствие: началото е в друга сменена част, или в това как кодът ѝ показва историята.{fed}"
    if feeding:
        return f"**{v.light.name}** – помага {told(feeding)}, но тази част я имаше и преди: тя го подхранва, не тя го е започнала."
    if v.before is not None:
        return f"**{v.light.name}** – идва от заявката ({number(v.light, v.before)} → {number(v.light, v.now)}), но никоя част сама не го оправя: няколко заедно."
    return f"**{v.light.name}** – никоя част сама не го променя. Старата снимка няма запазени заявки, затова променен промпт или махната бележка не личат оттук."


def back(f):
    return "" if f.back is None else f"; връща {max(0, min(100, round(100 * f.back)))} % от разликата"


def text_of(verdicts, rare, unasked, old_name, notes):
    out = [f"# Кой е виновен (сравнено с {old_name})", ""]
    out += ["- " + verdict_line(v) for v in verdicts]
    out += [f"- **{name}** – не може да се пита пак: {why}." for name, why in unasked]
    out += [f"- ⚠️ {n}" for n in notes]
    for v in verdicts:
        out += ["", f"## {v.light.name}", "", f"Питани пак {v.cases} отговора. Всичко ново: {number(v.light, v.now)}; всичко старо: {number(v.light, v.before)}."]
        if v.findings:
            out += ["", "| промяна | първа проба | решаваща проба | връща | |", "|---|---|---|---|---|"]
            for f in v.findings:
                mark = "натрупва" if f.piles_up and (f.sure or f.likely) else "🔴 виновна" if f.sure and not f.was_there else "🔴 подхранва" if f.sure else ("🟡 може би подхранва" if f.was_there else "🟡 вероятно") if f.likely else ""
                fresh = f"{number(v.light, f.fresh[0])} → {number(v.light, f.fresh[1])}" if f.fresh else "–"
                out.append(f"| {f.how} „{f.name}“ | {number(v.light, f.first[0])} → {number(v.light, f.first[1])} | {fresh} | "
                           f"{'–' if f.back is None else str(round(100 * f.back)) + ' %'} | {mark} |")
    if rare:
        out += ["", "Не са пробвани (в твърде малко от тези отговори): " + ", ".join(rare) + "."]
    return "\n".join(out) + "\n"


# ---------------------------------------------------------------- the model


def ask_model(connect):
    """A question straight to the local model; connect makes the connection."""
    def ask(request):
        # The whole answer at once. A reply is far shorter; a looped one is seen long before this.
        body = {k: v for k, v in request.items() if k != "stream_options"} | {"stream": False, "max_tokens": min(request.get("max_tokens") or 1500, 1500)}
        c = connect()
        try:
            c.request("POST", "/v1/chat/completions", json.dumps(body), {"Content-Type": "application/json"})
            r = c.getresponse()
            raw = r.read()
            if r.status != 200:
                raise OSError(f"the model answered {r.status}: {raw[:300]!r}")
        finally:
            c.close()
        said = json.loads(raw)["choices"][0]["message"]
        return said.get("content") or "", [t["function"]["name"] for t in said.get("tool_calls") or []]
    return ask
