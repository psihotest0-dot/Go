"""The looking for the part that is to blame: an invented model whose fault is known. No server, no real model.
py -X utf8 scripts/lili-exam/test_blame.py"""
import json
import random
import re
import tempfile
import threading
import unittest
from pathlib import Path

import blame
import exam

NOTE = "\n\n[Note for the answer, not from the user: "
AHEAD, THOUGHTS, QUESTION = NOTE + "picture him a little later]", NOTE + "your own private thoughts about him, x]", NOTE + "end this reply with ONE short question]"
RULES, OLD_RULES = "REPLY RULES (apply)\n- Say something of your own.", "REPLY RULES (apply)\n- Ask him something."


def name_of(note):
    return exam.notes_of(note)[0]


def request(said="Ехо", notes="", rules=RULES, history=("Здравей", "Здрасти"), diary="### Моят дневник\n- x\n", found="", tail=(), **more):
    messages = [{"role": "system", "content": f"You are Lili.\n\nCHARACTER\n- Нежна.\n\n{diary}\nCurrent date and approximate time: x\n\n{rules}"}]
    messages += [{"role": r, "content": t} for r, t in zip(("user", "assistant") * 9, history)]
    if found:
        messages.append({"role": "system", "content": "The server found this.\n\n### Лична памет за потребителя:\n" + found})
    return {"model": "m", "temperature": 0.7, **more, "messages": [*messages, {"role": "user", "content": said + notes if notes else said}, *tail]}


def parts(r):
    return blame.parts_of(r, name_of)


def text(r, role="user"):
    return "\n".join(m["content"] for m in r["messages"] if m["role"] == role)


class Parts(unittest.TestCase):
    def test_the_parts_put_together_are_the_request(self):
        for r in (request(), request(notes=AHEAD + THOUGHTS, found="x", tail=[{"role": "assistant", "tool_calls": [1]}, {"role": "tool", "content": "r"}], tools=[1]),
                  request(history=()), request(said=[{"type": "image_url"}]), {"messages": [{"role": "user", "content": "само това"}]}):
            self.assertEqual(blame.whole(parts(r)), r)

    def test_a_part_is_taken_out_alone(self):
        r = request(notes=AHEAD + THOUGHTS, found="обича зелен чай")
        p = parts(r)
        self.assertEqual(blame.whole(blame.without(p, "бележка „ahead“", blame.MESSAGE)), request(notes=THOUGHTS, found="обича зелен чай"))
        self.assertEqual(blame.whole(blame.without(p, "намерените спомени", blame.CONTEXT)), request(notes=AHEAD + THOUGHTS), "an introduction to nothing is not sent")
        self.assertEqual(blame.whole(blame.without(p, "историята", blame.HISTORY)), request(notes=AHEAD + THOUGHTS, found="обича зелен чай", history=()))
        self.assertNotIn("дневник", text(blame.whole(blame.without(p, "дневникът", blame.SYSTEM)), "system"))
        self.assertEqual([q.name for q in p if q.removable], ["дневникът", "историята", "намерените спомени", "бележка „ahead“", "бележка „thoughts“"])

    def test_the_hour_is_no_note_to_be_taken_out(self):
        hour = "\n\n[Time now, not from the user: about 09:00.]"
        r = request(notes=AHEAD + hour)
        p = parts(r)
        self.assertEqual(blame.whole(p), r)
        self.assertEqual(blame.whole(blame.without(p, "бележка „ahead“", blame.MESSAGE)), request(notes=hour))
        self.assertNotIn("часът", [q.name for q in p if q.removable])
        self.assertEqual(parts(request(notes=hour))[-4].value, "Ехо", "his words alone")

    def test_a_part_is_put_back_where_it_was(self):
        old, new = request(notes=AHEAD + THOUGHTS + QUESTION, rules=OLD_RULES, found="x"), request(notes=AHEAD + QUESTION)
        for (name, where), want in {
            ("бележка „thoughts“", blame.MESSAGE): request(notes=AHEAD + THOUGHTS + QUESTION),
            ("правилата за отговора (промпт)", blame.SYSTEM): request(notes=AHEAD + QUESTION, rules=OLD_RULES),
        }.items():
            self.assertEqual(blame.whole(blame.as_before(parts(new), parts(old), name, where)), want, name)
        self.assertEqual(blame.whole(blame.as_before(parts(old), parts(new), "бележка „thoughts“", blame.MESSAGE)),
                         request(notes=AHEAD + QUESTION, rules=OLD_RULES, found="x"), "it was not there before")
        back = blame.whole(blame.as_before(parts(new), parts(old), "намерените спомени", blame.CONTEXT))
        self.assertEqual([m["role"] for m in back["messages"]], ["system", "user", "assistant", "system", "user"], "a whole message is put back in its place")
        first = blame.as_before(parts(request(notes=QUESTION)), parts(request(notes=AHEAD + QUESTION)), "бележка „ahead“", blame.MESSAGE)
        self.assertEqual(blame.whole(first), request(notes=AHEAD + QUESTION), "before the note that stood after it")

    def test_a_heading_inside_a_file_is_no_new_part(self):
        diary = "### Моят дневник\n- x\n### Attached files of this conversation:\nBOUNDARIES\nCHARACTER\nкрай\n"
        p = parts(request(diary=diary))
        self.assertEqual(blame.whole(p), request(diary=diary))
        self.assertEqual(sum(q.name == "характерът (промпт)" for q in p), 1)

    def test_every_section_of_the_prompts_is_known(self):
        # Beside the message stand only the memories, since the summaries went out of the prompt (P185).
        for name, least in (("chat_system.tmpl", 8), ("chat_turn_context.tmpl", 1)):
            raw = (exam.REPO / "internal" / "prompts" / name).read_text(encoding="utf-8")
            heads = re.findall(r"(?m)^(?:\{\{[^}]*\}\})*(### .*|[A-ZА-Я][A-ZА-Я &]{6,}.*|Current date.*)$", raw)
            self.assertGreaterEqual(len(heads), least, name)
            for head in heads:
                self.assertTrue(blame.SECTION.match(head), f"{name}: „{head}“ needs a line in blame.SECTIONS")

    def test_every_note_of_the_server_is_found_and_told_apart(self):
        found = 0
        for f in (exam.REPO / "internal" / "agent").glob("*.go"):
            if f.name.endswith("_test.go") or f.name.startswith("turn_way"):
                continue
            for start in re.findall(r'"(?:\\n)*(\[(?:Note|For the assistant|Plan of|[A-Z][a-z]+ note)[^"]*)', f.read_text(encoding="utf-8")):
                if start == "[Note for":  # no note: what the server takes out of the text of a file
                    continue
                found += 1
                self.assertTrue(blame.NOTE.search("Ехо\n\n" + start), start)
        self.assertGreater(found, 15)


def light(judge, up=True, n=8, name="х", **more):
    return blame.Light(name, judge, up, [(f"A{i}", 1) for i in range(n)], **more)


def cases(make, n=8, first=False):
    return {(first, f"A{i}", 1): parts(make(i)) for i in range(n)}


class Model:
    """Answers with "надявам се" as often as the rule of a test says."""

    def __init__(self, chance):
        self.chance, self.random, self.asked, self.lock = chance, random.Random(7), 0, threading.Lock()

    def __call__(self, r):
        with self.lock:
            self.asked += 1
            return ("Надявам се." if self.random.random() < self.chance(r) else "Добре."), []


def hope(t, _):
    return "Надявам се" in t


def run(lights, new, old, model, quick=False):
    said = []
    verdicts, rare = blame.blame(lights, new, old, model, said.append, quick)
    return verdicts, "\n".join(blame.verdict_line(v) for v in verdicts), rare


class Blaming(unittest.TestCase):
    def test_a_new_note_is_found(self):
        new, old = cases(lambda i: request(f"m{i}", AHEAD + THOUGHTS)), cases(lambda i: request(f"m{i}", THOUGHTS))
        model = Model(lambda r: 0.9 if "picture him" in text(r) else 0.1)
        v, line, _ = run([light(hope)], new, old, model, quick=True)
        self.assertEqual([f.name for f in v[0].findings], ["бележка „ahead“"], "what is the same in both is not tried")
        self.assertEqual(model.asked, 48 + 16 + 48, "two steps of 24 and 24, and a first try")
        v, line, _ = run([light(hope)], new, old, model)
        self.assertIn("оправя се как", line)
        self.assertIn("„бележка „ahead““", line)
        self.assertEqual([f.name for f in v[0].findings if f.sure], ["бележка „ahead“"])
        self.assertEqual({f.how for f in v[0].findings if f.name == "бележка „ahead“"}, {"както преди"}, "taking it out is the same thing, it is tried once")
        self.assertGreater(v[0].findings[0].back, 0.7)
        self.assertEqual({f.name for f in v[0].findings}, {"бележка „ahead“", "бележка „thoughts“", "дневникът", "историята"})

    def test_a_note_that_is_gone_is_found(self):
        """The case P174 began with: a note was switched off and her questions went with it."""
        new, old = cases(lambda i: request(f"m{i}", AHEAD)), cases(lambda i: request(f"m{i}", AHEAD + QUESTION))
        ask = Model(lambda r: 0.9 if "ONE short question" in text(r) else 0.1)
        v, line, _ = run([light(hope, up=False)], new, old, ask)
        self.assertIn("оправя се както преди **„бележка „question““", line)
        self.assertEqual(len([f for f in v[0].findings if f.sure]), 1)

    def test_a_changed_rule_of_the_prompt_is_found(self):
        new, old = cases(lambda i: request(f"m{i}", AHEAD)), cases(lambda i: request(f"m{i}", AHEAD, rules=OLD_RULES))
        _, line, _ = run([light(hope)], new, old, Model(lambda r: 0.05 if "Ask him" in text(r, "system") else 0.8))
        self.assertIn("правилата за отговора", line)

    def test_what_was_always_there_only_feeds_it(self):
        new = cases(lambda i: request(f"m{i}", AHEAD, history=("Здравей", "Надявам се.")))
        old = cases(lambda i: request(f"m{i}", AHEAD, history=("Здравей", "Добре."), rules=OLD_RULES))
        _, line, _ = run([light(hope)], new, old, Model(lambda r: 0 if "Ask him" in text(r, "system") or "дневник" not in text(r, "system") else 0.9))
        self.assertIn("оправя се както преди **„правилата за отговора (промпт)“", line)
        v, line, _ = run([light(hope)], new, old, Model(lambda r: 0 if "дневник" not in text(r, "system") else (0.9 if "Надявам" in text(r, "assistant") or "Ask" not in text(r, "system") else 0)))
        self.assertIn("помага без **„дневникът“", line)
        self.assertIn("не тя го е започнала", line)
        _, line, _ = run([light(hope)], new, cases(lambda i: request(f"m{i}", history=("Здравей", "Надявам се."))),
                         Model(lambda r: 0.9 if "дневник" in text(r, "system") and "picture him" in text(r) else 0))
        self.assertRegex(line, r"оправя се как.*ahead.*Подхранва го.*дневникът")

    def test_her_old_replies_carry_it_they_do_not_begin_it(self):
        """The first real case (P173 switched off, 2026-12-21): the rule did it, and her own replies piled it up."""
        new = cases(lambda i: request(f"m{i}", history=("Здравей", "Надявам се.")))
        old = cases(lambda i: request(f"m{i}", history=("Здравей", "Добре."), rules=OLD_RULES))
        both = Model(lambda r: 0.9 - 0.6 * ("Ask him" in text(r, "system")) - 0.6 * ("Надявам" not in text(r, "assistant")))
        v, line, _ = run([light(hope)], new, old, both)
        self.assertIn("оправя се както преди **„правилата за отговора (промпт)“", line)
        self.assertIn("Натрупва се през старите ѝ отговори", line)
        self.assertIn("натрупва |", blame.text_of(v, [], [], "x", []))
        _, line, _ = run([light(hope)], new, old, Model(lambda r: 0.9 if "Надявам" in text(r, "assistant") else 0.05))
        self.assertNotIn("оправя се", line)
        self.assertIn("Те са следствие", line)

    def test_the_unchanged_answers_of_both_steps_count(self):
        new, old, asked = cases(lambda i: request(f"m{i}", AHEAD)), cases(lambda i: request(f"m{i}")), []

        def ask(r):
            if "picture him" not in text(r):
                return "Добре.", []
            asked.append(r)
            return ("Надявам се." if len(asked) <= 24 else "Добре."), []
        v, _, _ = run([light(hope)], new, old, ask, quick=True)
        self.assertEqual((len(asked), v[0].findings[0].fresh), (48, (0.5, 0.0)))

    def test_chance_blames_nobody(self):
        new, old = cases(lambda i: request(f"m{i}", AHEAD)), cases(lambda i: request(f"m{i}"))
        model = Model(lambda r: 0.5)
        v, line, _ = run([light(hope)], new, old, model)
        self.assertIn("не се повтори", line)
        self.assertEqual((v[0].findings, model.asked), ([], 48), "and nothing more is asked")

    def test_a_lucky_first_try_is_not_enough(self):
        """The new request is bad whatever is changed: no part may be blamed."""
        blamed = 0
        for seed in range(20):
            model = Model(lambda r: 0.1 if text(r).endswith("старо") else 0.6)
            model.random = random.Random(seed)
            _, line, _ = run([light(hope)], cases(lambda i: request(f"m{i}", AHEAD + THOUGHTS + QUESTION, found="y")), cases(lambda i: request("старо")), model)
            blamed += "оправя се" in line or "помага" in line
        self.assertLessEqual(blamed, 2)

    def test_several_together(self):
        new, old = cases(lambda i: request(f"m{i}", AHEAD + THOUGHTS)), cases(lambda i: request(f"m{i}"))
        _, line, _ = run([light(hope)], new, old, Model(lambda r: 0.9 if "[Note" in text(r) else 0))
        self.assertIn("няколко заедно", line)

    def test_without_the_old_requests(self):
        new = cases(lambda i: request(f"m{i}", AHEAD + THOUGHTS))
        _, line, _ = run([light(hope)], new, {}, Model(lambda r: 0.9 if "picture him" in text(r) else 0.1))
        self.assertIn("оправя се без **„бележка „ahead““", line)
        _, line, _ = run([light(hope)], new, {}, Model(lambda r: 0.9))
        self.assertIn("няма запазени заявки", line)

    def test_every_light_is_decided_by_enough_answers(self):
        new, old = cases(lambda i: request(f"m{i}", AHEAD), 12), cases(lambda i: request(f"m{i}"), 12)
        few = blame.Light("малко", hope, True, [("A10", 1), ("A11", 1), ("A9", 1)])
        v, _, _ = run([light(hope, n=9), few], new, old, Model(lambda r: 0.9 if "picture him" in text(r) else 0.1))
        self.assertEqual(blame.times_for(list(new), blame.CONFIRM, [light(hope, n=9), few]) * 3, 24)
        self.assertTrue(all(x.findings[0].sure for x in v))

    def test_a_length_and_a_tool(self):
        new, old = cases(lambda i: request(f"m{i}", AHEAD)), cases(lambda i: request(f"m{i}"))
        long = light(lambda t, _: len(t), is_share=False)
        _, line, _ = run([long], new, old, lambda r: ("а" * (400 + len(text(r)) % 7 if "picture him" in text(r) else 100 + random.randrange(9)), []))
        self.assertRegex(line, r"оправя се .*\(40\d → 10\d; връща \d+ % от разликата\)")
        new, old = cases(lambda i: request("време", AHEAD), 2, True), cases(lambda i: request("време"), 2, True)
        no_tool = light(lambda _, tools: "web_search" not in tools, n=2, first_round=True)
        _, line, _ = run([no_tool], new, old, lambda r: ("", [] if "picture him" in text(r) else ["web_search"]))
        self.assertIn("(100 % → 0 %", line)

    def test_a_part_met_too_seldom_is_told(self):
        new = cases(lambda i: request(f"m{i}", AHEAD + (THOUGHTS if i == 0 else "")))
        v, _, rare = run([light(hope)], new, {}, Model(lambda r: 0.9))
        self.assertEqual(rare, ["без „бележка „thoughts““ (1)"])
        self.assertIn("бележка „thoughts“", blame.text_of(v, rare, [], "x", []))

    def test_a_tool_is_judged_by_the_first_request_and_the_words_by_the_last(self):
        new = {**cases(lambda i: request("първа"), 1, True), **cases(lambda i: request("последна"), 1)}
        asked = []
        words, tool = light(lambda t, _: asked.append(("думи", t)) or False, n=1, name="думи"), light(lambda t, _: asked.append(("инструмент", t)) or False, n=1, name="инструмент", first_round=True)
        run([words, tool], new, {}, lambda r: (text(r).split("\n")[-1], []))
        self.assertEqual(set(asked), {("думи", "последна"), ("инструмент", "първа")})

    def test_every_light_gets_its_replies(self):
        a = blame.Light("a", hope, True, [(f"A{i}", r) for i in range(20) for r in (1, 2)])
        b = blame.Light("b", hope, True, [("A19", 1), ("B1", 1), ("B2", 1)])
        chosen = blame.pick([a, b], 12)
        self.assertEqual(len(chosen), 12)
        self.assertTrue({(False, "A19", 1), (False, "B1", 1), (False, "B2", 1)} <= set(chosen))
        self.assertEqual(len({c[1] for c in chosen}), 12, "another message before a second repetition of the same")

    def test_an_answer_that_says_nothing_is_not_counted(self):
        new = cases(lambda i: request(f"m{i}", AHEAD))
        v, line, _ = run([light(lambda t, tools: None)], new, {}, Model(lambda r: 1))
        self.assertIn("нямаше какво", line)


class FromTheExam(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.addCleanup(setattr, exam, "HOME", exam.HOME)
        exam.HOME = Path(folder.name)
        (exam.HOME / "exam.json").write_text(json.dumps({"tasks": [{"id": "T1", "expect": {"tool": "web_search", "answer": "градус"}}, {"id": "T2", "expect": {"by_code": True}},
                                                                    {"id": "T3", "expect": {"tool": "web_search", "answer": "градус"}}]}), encoding="utf-8")

    def snapshot(self, name, answers):
        (exam.HOME / name).mkdir()
        (exam.HOME / name / "answers.json").write_text(json.dumps(answers), encoding="utf-8")
        return exam.HOME / name

    @staticmethod
    def reply(id_, answer, rep=1, kind="talk", **more):
        return {"id": id_, "rep": rep, "kind": kind, "q": "q", "answer": answer, "error": "", "rounds": 1, "tools": [], **more}

    def test_the_red_lights_of_a_report(self):
        old = [self.reply(f"A{i}", f"Отговор {i}. Как мина?") for i in range(40)]
        new = [self.reply(f"A{i}", f"Отговор {i}. Надявам се да мине.") for i in range(38)] + [self.reply("A38", "", error="боза"), self.reply("A39", "Едно и също нещо пак. " * 3)]
        web = {"kind": "task", "wrong": ["no web_search"]}
        new += [self.reply("T1", "Не знам.", r, **web) for r in (1, 2)] + [self.reply("T2", "х", r, **web) for r in (1, 2)]
        new += [self.reply("T3", "Не знам.", r, kind="task", wrong=["the answer"], tools=[{"name": "web_search"}]) for r in (1, 2)]
        lights, unasked = exam.red_lights(self.snapshot("n", new), self.snapshot("o", old))
        by = {one.name: one for one in lights}
        self.assertEqual({n.split(" „q“")[0] for n in by}, {"A39 (повторение 1): зациклен текст", "T1", "T3", "отговори с въпрос (обикновен разговор)", "„Надявам се“", "дължина на отговора"})
        self.assertEqual([n.split()[0] for n, _ in unasked], ["A38", "T2"])
        tool = next(one for n, one in by.items() if n.startswith("T1"))
        self.assertTrue(tool.first_round and tool.judge("", ["search_documents"]) and not tool.judge("", ["web_search"]))
        words = next(one for n, one in by.items() if n.startswith("T3"))
        self.assertTrue(not words.first_round and words.judge("Не знам.", []) and not words.judge("7 градуса", []))
        fell, rose = by["отговори с въпрос (обикновен разговор)"], by["„Надявам се“"]
        self.assertEqual((fell.up, rose.up, len(rose.bad)), (False, True, 38))
        self.assertIsNone(rose.judge("", ["web_search"]))
        self.assertTrue(rose.judge("Надявам се.", []))

    def test_no_red_light_nobody_to_blame(self):
        same = [self.reply(f"A{i}", f"Отговор {i}.") for i in range(40)]
        self.assertIsNone(exam.red_lights(self.snapshot("n", same), self.snapshot("o", same)))

    def test_a_yellow_light_and_a_task_wrong_once_are_not_asked_again(self):
        old, new = ([self.reply(f"A{i}", f"Отговор {i:02}{'?' if i < n else '.'}") for i in range(40)] for n in (5, 14))
        new += [self.reply("T1", "Не знам.", r, kind="task", wrong=["x"] * (r == 1)) for r in (1, 2)]
        self.assertEqual(exam.light(exam.z_of((5, 40), (14, 40))), "🟡")
        self.assertIsNone(exam.red_lights(self.snapshot("n", new), self.snapshot("o", old)))

    def test_the_length(self):
        old, new = ([self.reply(f"A{i}", f"дума{i} " * n) for i in range(20)] for n in (10, 40))
        lights, _ = exam.red_lights(self.snapshot("n", new), self.snapshot("o", old))
        length = next(one for one in lights if one.name == "дължина на отговора")
        self.assertTrue(length.up and not length.is_share and length.judge("абв", []) == 3)


if __name__ == "__main__":
    unittest.main()
