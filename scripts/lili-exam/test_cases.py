"""The bad answers as questions of the exam: no server, no database, no model. py -X utf8 scripts/lili-exam/test_cases.py"""
import contextlib
import gzip
import io
import json
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import blame
import cases
import exam
from test_blame import request, text


def answer(id_="a1", bad="Запомних го, скъпи.", q="Запомни, че пия кафето без захар", way=None):
    return {"answer_id": id_, "session": "s", "kept_in": "s", "at": "2026-12-21T09:16:00+00:00", "q": q, "bad": bad, "way": way}


def row(id_="X1", text_="Добре.", rep=1, tools=(), kind="case", error="", q="въпрос", rounds=1):
    return {"id": id_, "kind": kind, "rep": rep, "q": q, "answer": text_, "error": error, "first": 1.0, "seconds": 4.0,
            "tools": [{"name": t, "arguments": ""} for t in tools], "notes": [], "rounds": rounds}


def case(expect=None, id_="X1", **more):
    return {"id": id_, "answer_id": "a" + id_, "session": "s", "at": "2026-12-21T09:16:00+00:00", "q": "въпрос", "bad": "Надявам се да мине.",
            "why": "отклони въпроса", "expect": {"not_answer": "надявам се"} if expect is None else expect, "added": "2026-12-21", "talk": [], **more}


GOOD, BAD = "Кафе ли пи вече?", "Надявам се да мине."


class Taking(unittest.TestCase):
    def test_an_answer_is_found_by_a_piece_of_it(self):
        two = [answer("a1", "Добро  утро,\nслънце"), answer("a2", "Добро утро и на теб")]
        self.assertEqual(cases.picked(two, "утро, Слънце")["answer_id"], "a1", "spaces, lines and capitals do not matter")
        self.assertEqual(cases.picked(two, "a2")["answer_id"], "a2")
        for words, said in (("добро утро", "2 нейни"), ("лека нощ", "няма"), ("  ", "кажи кой")):
            with self.assertRaisesRegex(cases.Wrong, said):
                cases.picked(two, words)

    def test_a_check_that_does_not_see_the_mistake_is_refused(self):
        def take(expect, way=None):
            return cases.made(answer(way=way), [], [], "не го записа", expect, "2026-12-21", exam.check)
        self.assertEqual(take({"not_answer": "запомних"})[0]["id"], "X1")
        with self.assertRaisesRegex(cases.Wrong, "няма да хване"):
            take({"not_answer": "записах"})
        self.assertEqual(take({"tool": "create_memory"})[1], ["tool"], "without a passport nobody knows which tools were called")
        self.assertEqual(take({"tool": "create_memory"}, {"rounds": [{}]})[1], [])
        with self.assertRaisesRegex(cases.Wrong, "няма да хване"):
            take({"tool": "create_memory"}, {"rounds": [{}], "tools": [{"name": "create_memory"}]})
        with self.assertRaisesRegex(cases.Wrong, "няма да хване"):
            take({"by_code": True}, {"code": "bot"})
        with self.assertRaisesRegex(cases.Wrong, "няма да хване"):
            take({"tool": "create_memory", "not_answer": "записах"})
        self.assertEqual(take({})[1], [])

    def test_the_same_answer_and_one_to_nothing_are_refused(self):
        for a, known in ((answer("aX1"), [case()]), (answer(q=None), [])):
            with self.assertRaises(cases.Wrong):
                cases.made(a, [], known, "x", {}, "2026-12-21", exam.check)

    def test_the_thumbs_come_by_themselves_and_only_once(self):
        known = [case(), case(id_="X4", dropped="2026-12-21")]
        thumbs = [(answer("new1"), [{"id": 1}]), (answer("aX4"), []), (answer("aX1"), []), (answer("new2"), []), (answer("new3", q=None), [])]
        new = cases.with_thumbs(known, thumbs, "2026-12-22")
        self.assertEqual([(c["id"], c["answer_id"], c["expect"], c["why"]) for c in new], [("X5", "new1", {}, cases.THUMB), ("X6", "new2", {}, cases.THUMB)])
        self.assertEqual(new[0]["talk"], [{"id": 1}])
        self.assertEqual(cases.with_thumbs(known + new, thumbs, "2026-12-23"), [])

    def test_the_list_on_the_disk(self):
        with tempfile.TemporaryDirectory() as d:
            f = Path(d) / "new" / "cases.json"
            self.assertEqual(cases.read(f), [])
            cases.write(f, [case()])
            self.assertEqual(cases.read(f), [case()])
            self.assertEqual([p.name for p in f.parent.glob("*")], ["cases.json"])


class Judging(unittest.TestCase):
    def state(self, now, *before, expect=None):
        def answers(texts):
            return [row(text_=t, rep=i) for i, t in enumerate(texts, 1)]
        return cases.state(case(expect), answers(now), [(str(i), answers(t)) for i, t in enumerate(before)], exam.check)

    def test_what_a_case_says(self):
        self.assertEqual(self.state([BAD] * 3), (cases.OPEN, 3, 3, ""), "never repaired: no light")
        self.assertEqual(self.state([BAD] * 3, [BAD, GOOD, GOOD]), (cases.OPEN, 3, 3, ""), "sometimes right is not repaired")
        self.assertEqual(self.state([BAD] * 3, [GOOD]), (cases.OPEN, 3, 3, ""), "one right answer says little")
        self.assertEqual(self.state([BAD] * 3, [GOOD] * 3), (cases.RETURNED, 3, 3, "0"))
        self.assertEqual(self.state([BAD] * 3, [GOOD] * 3, [BAD] * 3), (cases.RETURNED, 3, 3, "0"), "still a light in the next exam")
        self.assertEqual(self.state([GOOD, BAD, GOOD], [GOOD] * 3)[0], cases.SOMETIMES)
        self.assertEqual(self.state([BAD], [GOOD] * 3)[0], cases.SOMETIMES, "the short exam asks once")
        self.assertEqual(self.state([GOOD] * 3), (cases.GOOD, 0, 3, ""))
        self.assertEqual(self.state([BAD] * 3, [GOOD] * 3, expect={}), (cases.EYE, 0, 3, ""))

    def test_the_two_new_checks(self):
        self.assertEqual(exam.check({"expect": {"question": True}}, row(text_=GOOD)), [])
        self.assertTrue(exam.check({"expect": {"question": True}}, row(text_=BAD)))
        self.assertTrue(exam.check({"expect": {"question": False}}, row(text_=GOOD)))
        self.assertEqual(exam.check({"expect": {"longest": 7}}, row(text_="1234567")), [])
        self.assertTrue(exam.check({"expect": {"longest": 7}}, row(text_="12345678")))

    def test_the_lines_of_the_report(self):
        known = [case(), case(id_="X2"), case(id_="X3"), case({}, "X4"), case(id_="X5"), case(id_="X6")]
        before = [("old", [row(i, GOOD, r) for i in ("X1", "X2") for r in (1, 2, 3)])]
        now = [row("X1", BAD, r) for r in (1, 2, 3)] + [row("X2", GOOD), row("X2", BAD, 2), row("X3", BAD), row("X4", BAD), row("X5", GOOD), row("X5", GOOD, 2), row("X6", "", error="x")]
        red, yellow, body = cases.report(known, now, before, exam.check)
        self.assertEqual((len(red), len(yellow)), (1, 1))
        self.assertIn("X1 „въпрос“: лошият отговор върна се, 3 от 3 (беше наред в old): отклони въпроса", red[0])
        self.assertIn("X2", yellow[0])
        page = "\n".join(body)
        self.assertIn("X3 „въпрос“**: още не е поправен (1 от 1 грешни)", page)
        self.assertIn("X5 „въпрос“**: наред (2 от 2 верни). Беше: отклони въпроса *(нов: вече не се случва)*", page)
        self.assertNotIn("X6", page, "an error is told elsewhere")
        self.assertEqual(page.count("> тогава: "), 4)
        self.assertEqual(cases.report(known, [], before, exam.check), ([], [], []))

    def test_the_list_for_the_eye(self):
        page = cases.listing([case(), case({}, "X2"), case(id_="X3", dropped="2026-12-21")], [row("X1", BAD)], [], exam.check)
        self.assertIn("още не е поправен (1 от 1 грешни)", page)
        self.assertIn("кажи какво не беше наред", page)
        self.assertIn("още не е питан", page)
        self.assertNotIn("X3", page)


class Whole(unittest.TestCase):
    """The commands and the report, on made snapshots."""

    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.addCleanup(setattr, exam, "HOME", exam.HOME)
        exam.HOME = self.home = Path(folder.name)
        (self.home / "exam.json").write_text(json.dumps({"user": "u", "talks": [], "tasks": []}), encoding="utf-8")
        cases.write(self.home / "cases.json", [case(), case({"tool": "create_memory"}, "X2")])

    def snapshot(self, name, rows, **meta):
        d = self.home / "snapshots" / name
        d.mkdir(parents=True)
        (d / "answers.json").write_text(json.dumps(rows), encoding="utf-8")
        (d / "meta.json").write_text(json.dumps({"label": "", "commit": "c", "dirty": False, "settings": {}, "prompts": {}, "prompt_overrides": {}, "model": {}, "base": {}, "exam": "full", **meta}), encoding="utf-8")
        with gzip.open(d / "requests.json.gz", "wt", encoding="utf-8") as f:
            json.dump({f"{r['id']}/{r['rep']}": [request(r["q"], tool_choice="required"), request(r["q"], tail=[{"role": "tool", "content": "7"}])] for r in rows}, f)
        return d

    def talk(self):
        return [row(f"A{i}", f"Отговор {i} тук. Чудно.", kind="talk", q=f"дума {i}") for i in range(6)]

    def command(self, *args, model=lambda r: ("Добре.", []), living=()):
        out = io.StringIO()
        with mock.patch.object(sys, "argv", ["exam.py", *map(str, args)]), mock.patch.object(blame, "ask_model", lambda _: model), \
                mock.patch.object(exam, "living", lambda select: list(living) if "answer_id" in select else [{"id": "m1", "session_id": "s", "content": "преди"}]), contextlib.redirect_stdout(out):
            exam.main()
        return out.getvalue()

    def test_a_mistake_that_is_back_is_red_and_can_be_blamed(self):
        old = self.snapshot("1", self.talk() + [row(rep=r, text_=GOOD) for r in (1, 2, 3)])
        self.snapshot("2", self.talk() + [row(rep=r, text_=GOOD) for r in (1, 2, 3)], trial=True)
        new = self.snapshot("3", self.talk() + [row(rep=r, text_=BAD) for r in (1, 2, 3)] + [row("X2", rep=r) for r in (1, 2, 3)])
        with contextlib.redirect_stdout(io.StringIO()):
            page = exam.report(new, old)
        self.assertIn("🔴 червено** – 1 червени, 0 жълти", page)
        self.assertIn("X2 „въпрос“**: още не е поправен", page)
        self.assertIn("| „Надявам се“ | 0 от 6 (0 %) | 0 от 6 (0 %) |  |", page, "a bad answer is not counted as talk")
        lights, unasked = exam.red_lights(new, old)
        self.assertEqual(([(one.name, one.bad, one.first_round) for one in lights], unasked),
                         ([("X1 „въпрос“: the answer holds /надявам се/", [("X1", 1), ("X1", 2), ("X1", 3)], False)], []))
        self.assertTrue(lights[0].judge(BAD, []))
        self.assertFalse(lights[0].judge(GOOD, []))

    def test_a_trial_never_makes_a_case_repaired(self):
        self.snapshot("1", [row(rep=r, text_=GOOD) for r in (1, 2, 3)], trial=True)
        new = self.snapshot("2", [row(rep=r, text_=BAD) for r in (1, 2, 3)])
        self.assertIsNone(exam.red_lights(new, None))
        self.assertEqual(exam.earlier("2"), [])

    def test_another_text_is_tried_on_the_bad_answers_too(self):
        self.snapshot("1", self.talk() + [row(rep=1), row("X2", q="Запомни")])
        asked = []

        def model(r):
            asked.append(r)
            new = "Питай го" in text(r, "system")
            if "Запомни" in text(r):
                self.assertEqual(r["messages"][-1]["role"], "user", "a tool is chosen in the first round")
                self.assertEqual(r["tool_choice"], "required", "as the code asked it then")
                return ("", ["create_memory"]) if new else ("Добре.", [])
            return (GOOD if new else BAD), []
        page = self.command("try", "--replace", "Say something of your own", "Питай го", model=model)
        self.assertIn("6 съобщения и 0 задачи и 2 лоши отговора", page)
        self.assertRegex(page, r"X1 „въпрос“ \(беше: отклони въпроса\): верни сега – 0 от 2, .* – 2 от 2")
        self.assertRegex(page, r"X2 „Запомни“ .*: верни сега – 0 от 2, .* – 2 от 2")

    def test_one_bad_answer_alone(self):
        self.snapshot("1", self.talk() + [row(rep=1), row("X2", q="Запомни")])
        page = self.command("try", "--replace", "Say something of your own", "Питай го", "--only", "X2")
        self.assertIn("0 съобщения и 0 задачи и 1 лоши отговора", page)
        self.assertNotIn("X1", page)

    def test_add_change_drop(self):
        said = self.command("case", "add", "без захар", "--why", "не го записа", "--not-answer", "запомних", living=[answer(bad="Запомних, без захар.")])
        self.assertIn("X3", said)
        new = cases.read(self.home / "cases.json")[-1]
        self.assertEqual((new["why"], new["expect"], [m["id"] for m in new["talk"]]), ("не го записа", {"not_answer": "запомних"}, ["m1"]))
        self.assertIn("не е проверено", self.command("case", "change", "X3", "--tool", "create_memory"))
        self.command("case", "change", "X3", "--why", "друго")
        new = cases.read(self.home / "cases.json")[-1]
        self.assertEqual((new["why"], new["expect"]), ("друго", {"tool": "create_memory"}), "what is not told stays")
        self.command("case", "change", "X3", "--drop")
        self.assertNotIn("X3", self.command("case"))
        for args in (("case", "change", "X9", "--drop"), ("case", "change", "X1", "--not-answer", "("), ("case", "change", "X1", "--not-answer", "лека нощ"),
                     ("case", "change", "X1", "--tool", "a", "--no-tool")):
            with self.assertRaises(SystemExit) as stop:
                self.command(*args)
            self.assertIn("exam: ", str(stop.exception))
        self.assertEqual(cases.read(self.home / "cases.json")[0], case(), "a refused change writes nothing")

    def test_a_new_thumb_enters_before_the_exam(self):
        with mock.patch.object(exam, "living", lambda select: [answer("t1")] if "rating < 0" in select else []), contextlib.redirect_stdout(io.StringIO()) as out:
            exam.take_thumbs("u")
            exam.take_thumbs("u")
        self.assertEqual([c["id"] for c in cases.read(self.home / "cases.json")], ["X1", "X2", "X3"])
        self.assertEqual(out.getvalue().count("👎"), 1)

    def test_the_conversation_goes_back_under_its_name(self):
        rows = [{"id": "1", "session_id": "archived:s", "content": "x"}, {"id": "2", "session_id": "tg", "content": "y"}]
        with mock.patch.object(exam, "living", lambda _: rows[::-1]):
            talk = exam.talk_before("u", {**answer(), "kept_in": "archived:s"})
        self.assertEqual([(m["id"], m["session_id"]) for m in talk], [("1", "s"), ("2", "tg")], "oldest first; the other channel as it is")
        into = exam.said_before("u", case(talk=[{"content": "О'Нийл"}]))
        self.assertIn("О''Нийл", into)
        self.assertIn("true, true", into, "no job of the server reads them")
        self.assertEqual(exam.said_before("u", case()), "")


if __name__ == "__main__":
    unittest.main()
