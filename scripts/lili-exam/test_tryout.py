"""Another text of the prompt, tried on kept requests with an invented model.
py -X utf8 scripts/lili-exam/test_tryout.py"""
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
import exam
import tryout
from test_blame import AHEAD, RULES, THOUGHTS, parts, request, text


def changed(change, r):
    return blame.whole(change.apply(parts(r)))


class Texts(unittest.TestCase):
    def test_a_section_of_a_file_takes_the_place_of_the_old_one(self):
        r = request(notes=AHEAD, found="обича зелен чай")
        new = "REPLY RULES (apply)\n- Пиши кратко."
        self.assertEqual(changed(tryout.of_file("a", new + "\n\n"), r), request(notes=AHEAD, found="обича зелен чай", rules=new))
        both = changed(tryout.of_file("a", "CHARACTER\n- Смела.\n" + new), r)
        self.assertIn("CHARACTER\n- Смела.\n\n### Моят дневник", text(both, "system"), "the empty line between the sections stays")
        self.assertIn("You are Lili.", text(both, "system"), "a section that is not in the file stays as it was")

    def test_the_written_prompt_given_back_changes_nothing(self):
        r = request(notes=AHEAD)
        written = tryout.prompt_text(parts(r))
        self.assertEqual(changed(tryout.of_file("a", written), r), r)
        self.assertNotIn("дневник", written)
        self.assertIn(RULES, written)

    def test_a_whole_other_prompt(self):
        new = changed(tryout.of_file("a", "Ти си Лили.\n\nПРАВИЛА\n- Кратко.", everything=True), request(notes=AHEAD))
        system = text(new, "system")
        self.assertTrue(system.startswith("Ти си Лили.\n\nПРАВИЛА\n- Кратко.\n\n### Моят дневник"), system)
        self.assertIn("Current date", system)
        for old in ("CHARACTER", "REPLY RULES", "You are Lili"):
            self.assertNotIn(old, system)
        self.assertEqual(new["messages"][1:], request(notes=AHEAD)["messages"][1:])

    def test_a_new_note_goes_last(self):
        note = "[Note for the answer, not from the user: смей се]"
        self.assertEqual(changed(tryout.of_file("a", note), request(notes=AHEAD)), request(notes=AHEAD + "\n\n" + note))

    def test_other_words_only_where_the_code_wrote_them(self):
        r = request("picture him, моля", AHEAD, history=("picture him", "picture him"))
        new = changed(tryout.of_words("picture him", "imagine him"), r)
        self.assertEqual(new, request("picture him, моля", AHEAD.replace("picture", "imagine"), history=("picture him", "picture him")))

    def test_what_cannot_be_tried_is_told(self):
        for bad, words in (("", "празен"), ("CHARACTER\n{{if .Curious}}x{{end}}", "шаблон"), ("Бъди мила.", "позната секция")):
            with self.assertRaisesRegex(tryout.Wrong, words):
                tryout.of_file("a", bad)
        with self.assertRaisesRegex(tryout.Wrong, "нито една"):
            tryout.ask({1: parts(request())}, [tryout.of_words("няма го", "x")], 1, lambda r: ("", []), print)


class Sheets(unittest.TestCase):
    def test_the_sheet_and_its_key(self):
        change = tryout.of_words("a", "b")
        answers = {tryout.NOW: {i: [(f"старо {i}", [])] for i in range(9)}, change.name: {i: [(f"ново {i}", [])] for i in range(8)} | {8: [("", ["web_search"])]}}
        page, key = tryout.sheet(answers, [change], {i: f"въпрос {i}" for i in range(9)}, 8, "s")
        self.assertNotIn("въпрос 8", page, "a call of a tool is no answer to choose")
        self.assertEqual({k["A"] for k in key.values()}, {tryout.NOW, change.name}, "mixed")
        self.assertNotIn(change.name, page)
        for n, order in key.items():
            block = page.split(f"## {n}. ")[1].split("## ")[0]
            for letter, name in order.items():
                self.assertIn("старо" if name == tryout.NOW else "ново", block.split(f"**{letter}:**")[1].split("**")[0])
        choices = " ".join(f"{n}{next(a for a, name in order.items() if name == change.name)}" for n, order in key.items() if n != "3") + " 3="
        self.assertEqual(tryout.opened(key, choices), {tryout.NOW: 0, change.name: 7, "=": 1})
        self.assertEqual(tryout.opened({"1": {"A": "x", "B": "y"}}, "1в"), {"x": 0, "y": 1, "=": 0}, "a Bulgarian letter")
        for bad in ("", "1A 1B", "77A", "1C"):
            with self.assertRaises(tryout.Wrong):
                tryout.opened(key, bad)


class Whole(unittest.TestCase):
    """The commands, on a made snapshot, with an invented model."""

    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.addCleanup(setattr, exam, "HOME", exam.HOME)
        exam.HOME = self.home = Path(folder.name)
        (self.home / "exam.json").write_text(json.dumps({"tasks": [{"id": i, "expect": {"tool": "web_search", "answer": "градус"}} for i in ("T1", "T2")]}), encoding="utf-8")
        rows = [{"id": f"A{i}", "rep": 1, "kind": "talk", "q": f"въпрос {i}", "answer": "x", "rounds": 1, "tools": [], "error": ""} for i in range(30)]
        rows += [{**rows[0], "id": i, "kind": "task"} for i in ("T1", "T2")]
        kept = {f"A{i}/1": [request(f"въпрос {i}", THOUGHTS)] for i in range(30)}
        kept |= {"T1/1": [request("времето?"), request("времето?", tail=[{"role": "tool", "content": "7"}])], "T2/1": [request("новини?", tool_choice="required", tools=["web_search"])]}
        kept["A0/1"][0]["tools"] = ["web_search", "files"]
        kept["A5/1"].append(request("въпрос 5", THOUGHTS, tail=[{"role": "tool", "content": "намерено"}]))
        for name, trial in {"1": False, "2": True}.items():
            d = self.home / "snapshots" / name
            d.mkdir(parents=True)
            (d / "answers.json").write_text(json.dumps(rows), encoding="utf-8")
            (d / "meta.json").write_text(json.dumps({"trial": trial}), encoding="utf-8")
            with gzip.open(d / "requests.json.gz", "wt", encoding="utf-8") as f:
                json.dump(kept, f)

    def command(self, *args, model=lambda r: ("Добре.", [])):
        out = io.StringIO()
        with mock.patch.object(sys, "argv", ["exam.py", *map(str, args)]), mock.patch.object(blame, "ask_model", lambda _: model), contextlib.redirect_stdout(out):
            exam.main()
        return out.getvalue()

    def test_from_the_written_prompt_to_the_opened_sheet(self):
        f, asked = self.home / "new.txt", []
        self.command("try", "--write", f)
        f.write_text(f.read_text(encoding="utf-8").replace("Say something of your own", "Питай го"), encoding="utf-8")

        def model(r):
            asked.append(r)
            new = "Питай го" in text(r, "system")
            if "времето" in text(r) or "новини" in text(r):
                self.assertEqual(r["messages"][-1]["role"], "user", "a tool is chosen in the first round")
                self.assertEqual((r.get("tool_choice"), r["tools"]), (None, ["web_search", "files"]), "the code does not force it")
                self.assertEqual(text(r, "assistant"), "", "at the start of a conversation")
                return ("Не знам.", []) if new else ("", ["web_search"])
            return "Как мина?" if new else "Надявам се.", ["files"] if new and "въпрос 7" in text(r) else []
        said = self.command("try", f, model=model)
        self.assertIn("30 съобщения и 2 задачи от 1,", said, "not the trial")
        self.assertEqual(len(asked), 32 * 2 * 2)
        self.assertEqual({r["messages"][-1]["role"] for r in asked if "въпрос 5" in text(r)}, {"tool"}, "the words are written in the last round")
        self.assertIn("(не трябва): сега – 0 от 60, new.txt – 2 от 60", said)
        self.assertRegex(said, r"отговори с въпрос \(обикновен разговор\) \| 0 % \| 100 % \| \*\*↑\*\*")
        self.assertRegex(said, r"„Надявам се“ \| 100 % \| 0 % \| \*\*↓\*\*")
        self.assertIn("T1 „въпрос 0“: верни сега – 2 от 2, new.txt – 0 от 2", said)
        where = max((self.home / "tries").glob("*"))
        self.assertEqual({p.name for p in where.glob("*")}, {"report.md", "sheet.md", "key.json", "answers.json", "text_1_new.txt"})
        key = json.loads((where / "key.json").read_text(encoding="utf-8"))
        self.assertEqual(len(key), 10)
        self.assertIn("new.txt: 1", self.command("sheet", "1" + next(a for a, n in key["1"].items() if n == "new.txt"), "2="))

    def test_the_quick_one_takes_fewer_replies(self):
        self.assertIn("24 съобщения и 2 задачи", self.command("try", "--quick", "--replace", "Say something", "Питай го"))

    def test_the_same_text_and_no_text_are_refused(self):
        self.command("try", "--write", self.home / "same.txt")
        for args in (("try", self.home / "same.txt"), ("try",), ("try", "--replace", "a", "b", "--only", "Z")):
            with self.assertRaises(SystemExit) as stop:
                self.command(*args)
            self.assertIn("exam: ", str(stop.exception))
        self.assertFalse((self.home / "tries").exists())


if __name__ == "__main__":
    unittest.main()
