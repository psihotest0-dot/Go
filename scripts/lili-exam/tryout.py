"""Another text for a part of the prompt, tried on the real messages before the code of Lili is touched (P174).

The requests of the newest exam are asked again, straight to the local model: as they are, and with the new
text in the place of the old one. What can be counted is counted as in the exam; what cannot is chosen by a
person on a blind sheet. Nothing here knows the server or the database; see README.md.
"""
import json
import random
import re
from dataclasses import dataclass

import blame

NOW = "сега"
LETTERS = "ABCDEF"


class Wrong(Exception):
    """The text cannot be tried; the words are for the person."""


@dataclass
class Change:
    name: str
    apply: object  # the parts of a request -> its parts with the change


def fixed(part):
    return part.where == blame.SYSTEM and not part.removable and part.name != "часът"


def with_space_of(new, old):
    """The new text with the empty lines the old one ended with."""
    return new.rstrip() + old[len(old.rstrip()):]


def of_file(name, text, everything=False):
    """The change a file asks for: other sections (by their headings), a new note, or a whole other prompt."""
    text = text.replace("\r\n", "\n").strip("\ufeff\n ")
    if not text:
        raise Wrong(f"{name}: празен файл")
    if "{{" in text:
        raise Wrong(f"{name}: това е шаблон. Тук се дава готов текст (`try --write ФАЙЛ` го записва); шаблон се пробва с целия изпит: run --set PROMPTS_DIR=папка")
    if everything:
        def whole(parts):
            return [blame.Part("нов промпт", blame.SYSTEM, text + "\n\n")] + [p for p in parts if not fixed(p)]
        return Change(name, whole)
    if text.startswith("[Note for the "):
        def note(parts):
            at = next(i for i, p in enumerate(parts) if p.where > blame.MESSAGE)
            if not isinstance(parts[at - 1].value, str):
                return parts
            return parts[:at] + [blame.Part("нова бележка", blame.MESSAGE, "\n\n" + text)] + parts[at:]
        return Change(name, note)
    new = {p.name: p.value for p in blame.sections(text, blame.SYSTEM)}
    if set(new) == {"началото (промпт)"} and not text.startswith("You are Lili"):
        raise Wrong(f"{name}: няма позната секция. Нов промпт с други заглавия се пробва с --whole, един израз – с --replace")

    def sections(parts):
        return [blame.Part(p.name, p.where, with_space_of(new[p.name], p.value), p.removable) if p.where == blame.SYSTEM and p.name in new else p for p in parts]
    return Change(name, sections)


def of_words(old, new):
    """The change of an expression, wherever the code wrote it: the prompt, what was found, a note. What the
    two of them said stays as it was."""
    def words(parts):
        return [blame.Part(p.name, p.where, p.value.replace(old, new), p.removable)
                if isinstance(p.value, str) and p.name != "съобщението" else p for p in parts]
    return Change(f"„{short(old)}“ → „{short(new)}“", words)


def short(text):
    text = " ".join(text.split())
    return text if len(text) <= 40 else text[:39] + "…"


def prompt_text(parts):
    """The fixed part of the prompt as it is now, to be edited and given back as a file."""
    return "".join(p.value.rstrip() + "\n\n" for p in parts if fixed(p)).rstrip() + "\n"


def unforced(request, tools):
    """The first request of a task as it is when the code does not see what is asked, at the start of a conversation:
    every tool is offered and none has to be called. The code forces the tool of what it knows, so only this shows what
    a prompt does to them. After a long talk Gemma hardly calls a tool by herself (1 of 14, and 9 of 9 at the start,
    2026-12-21): there is nothing left there for a prompt to spoil."""
    messages = request["messages"]
    last = max(i for i, m in enumerate(messages) if m["role"] == "user")
    return {**{k: v for k, v in request.items() if k != "tool_choice"}, "tools": tools,
            "messages": [m for m in messages[:last] if m["role"] == "system"] + [messages[last]]}


def spread(ids, limit):
    """At most limit of them, evenly: every talk is in it."""
    return ids if len(ids) <= limit else [ids[i * len(ids) // limit] for i in range(limit)]


def ask(cases, changes, times, model, say):
    """case -> parts, asked as they are and with every change: name -> {case: [(text, tools)]}."""
    jobs, met = [], {c.name: 0 for c in changes}
    for case, parts in cases.items():
        same = blame.whole(parts)
        jobs.append((case, (NOW, "", -1), same, times))
        for c in changes:
            request = blame.whole(c.apply(parts))
            if request != same:
                met[c.name] += 1
                jobs.append((case, (c.name, "", blame.SYSTEM), request, times))
    for name, n in met.items():
        if not n:
            raise Wrong(f"{name}: не променя нито една от заявките (текстът не е намерен или е същият)")
        if n < len(cases):
            say(f"{name}: сменя {n} от {len(cases)} заявки; сравнява се само там")
    return {variant[0]: trial.answers for variant, trial in blame.ask_all(jobs, model, say).items()}


def table(answers, changes, counters, mean_length):
    """counters: name -> (the cases it is for, text -> bool). The new shares next to those of today, on the same replies."""
    out = ["| | " + " | ".join(f"{NOW} | {c.name} | " for c in changes) + "|", "|---|" + "---|" * 3 * len(changes)]

    def cell(values, share):
        return "–" if not values else f"{round(100 * sum(values) / len(values))} %" if share else str(round(sum(values) / len(values)))
    for name, (cases, holds) in [*counters.items(), (mean_length, (None, len))]:
        row = [name]
        for c in changes:
            mine = [k for k in answers[c.name] if cases is None or k in cases]
            a, b = ([holds(t) for k in mine for t, tools in answers[v][k] if t.strip() or not tools] for v in (NOW, c.name))
            z = blame.z_of(a, b)
            row += [cell(a, name != mean_length), cell(b, name != mean_length), ("**" if abs(z) >= blame.SURE else "") + ("↑" if z > 0 else "↓") + ("**" if abs(z) >= blame.SURE else "") if abs(z) >= blame.LIKELY else ""]
        out.append("| " + " | ".join(row) + " |")
    return out


def sheet(answers, changes, said, pairs, seed):
    """The blind sheet and its key: the first answers to the same message, in a mixed order."""
    dice, names = random.Random(seed), [NOW, *(c.name for c in changes)]
    cases = [k for k in answers[NOW] if all(answers[n].get(k) and answers[n][k][0][0].strip() for n in names)]
    dice.shuffle(cases)
    out = ["# Сляп лист", "", f"За всяко твое съобщение има {len(names)} отговора на Лили в разбъркан ред. Напиши кой ти харесва най-много, или „=“, ако няма разлика. Например: 1A 2B 3=", ""]
    key = {}
    for n, case in enumerate(cases[:pairs], 1):
        order = names[:]
        dice.shuffle(order)
        key[str(n)] = dict(zip(LETTERS, order))
        out += [f"## {n}. „{said[case]}“", ""]
        for letter, name in key[str(n)].items():
            out += [f"**{letter}:**", "", "> " + answers[name][case][0][0].strip().replace("\n", "\n> "), ""]
    return "\n".join(out), key


def opened(key, choices):
    """What the choices on the sheet were for: name -> how many."""
    found = re.findall(r"(\d+)\s*[.:)]?\s*([A-FАВСЕa-fавсе=])", choices)
    alike = dict(zip("АВСЕ", "ABCE"))  # the same letters on a Bulgarian keyboard
    counts = {name: 0 for name in next(iter(key.values())).values()} | {"=": 0}
    if not found or len({n for n, _ in found}) != len(found):
        raise Wrong("не разбрах изборите; пиши ги така: 1A 2B 3=")
    for n, letter in found:
        letter = alike.get(letter.upper(), letter.upper())
        if n not in key or letter != "=" and letter not in key[n]:
            raise Wrong(f"в листа няма {n}{letter}")
        counts["=" if letter == "=" else key[n][letter]] += 1
    return counts


def saved(answers):
    return json.dumps({name: {"/".join(map(str, k)): v for k, v in by_case.items()} for name, by_case in answers.items()}, ensure_ascii=False, indent=1)
