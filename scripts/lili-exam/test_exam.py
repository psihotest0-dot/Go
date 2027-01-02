"""The counting of exam.py: no server, no database, no model. py -X utf8 scripts/lili-exam/test_exam.py"""
import contextlib
import io
import json
import re
import tempfile
import unittest
from pathlib import Path

import exam


def reply(id_="A1", answer="Добре.", kind="talk", rep=1, tools=(), notes=(), rounds=1, wrong=None, error="", seconds=4.0):
    row = {"id": id_, "kind": kind, "rep": rep, "q": "въпрос", "answer": answer, "error": error, "first": 1.0, "seconds": seconds,
           "tools": [{"name": t, "arguments": ""} for t in tools], "notes": list(notes), "rounds": rounds}
    return {**row, "wrong": wrong} if wrong is not None else row


class Reading(unittest.TestCase):
    def test_the_notes_are_named(self):
        text = ("Добро утро\n\n[Note for the answer, not from the user: time has passed. It is now 9.]"
                "\n\n[Note for the answer, not from the user: your own private thoughts about him, x]"
                "\n\n[Note for the answer, not from the user: end this reply with ONE short question about a specific detail]")
        self.assertEqual(exam.notes_of(text), ["gap", "thoughts", "question"])
        self.assertEqual(exam.notes_of("Виж [1] и [тук]"), [], "his own brackets are no notes")
        self.assertEqual(exam.notes_of("x\n\n[Note for the answer, not from the user: brand new thing]"), ["? brand new thing]"])

    def test_the_report_of_the_bills_is_not_sent(self):
        # 2027-01-02: it was written into the conversation with the real date, and read as the answer to seven messages.
        # The month is of this computer, as the server's: now() of the database is the clock of the exam.
        self.assertIn(f"VALUES ('u', '{exam.today()[:7]}-01', 'exam')", exam.back_to("u", exam.local("2026-12-21 09:00")))

    def test_a_streamed_answer_is_put_together(self):
        parts = [{"content": "Здра"}, {"content": "вей"}, {"tool_calls": [{"index": 0, "function": {"name": "web_search", "arguments": '{"q'}}]},
                 {"tool_calls": [{"index": 0, "function": {"arguments": '":1}'}}]}]
        raw = "".join("data: " + json.dumps({"choices": [{"delta": p}]}) + "\n\n" for p in parts) + "data: [DONE]\n\n"
        self.assertEqual(exam.stream_of(raw.encode()), ("Здравей", [{"name": "web_search", "arguments": '{"q":1}'}]))

    def test_the_way_of_a_turn(self):
        def call(request, answer):
            return {"path": "/v1/chat/completions", "request": request, "start": 1.0, "end": 2.0,
                    "response": json.dumps({"choices": [{"message": answer}]}).encode()}
        chat = {"stream": True, "messages": [{"role": "system", "content": "Monday, 2026-12-21, about 09:00"},
                                             {"role": "user", "content": "Ехо\n\n[Note for the answer, not from the user: this is light talk. x]"}]}
        way = exam.way_of([
            call({"response_format": {"json_schema": {"schema": {"properties": {"plan": {}}}}}, "messages": []}, {"content": '{"plan": true}'}),
            call(chat, {"tool_calls": [{"function": {"name": "search_documents", "arguments": "{}"}}]}), call(chat, {"content": "Ето."})])
        self.assertEqual([h["what"] for h in way["helpers"]], ["ahead?"])
        self.assertEqual([t["name"] for t in way["tools"]], ["search_documents"])
        self.assertEqual((way["rounds"], way["notes"], way["clock"]), (2, ["light"], "Monday, 2026-12-21, about 09:00"))

    def test_the_calls_of_the_code_count(self):
        """A page the code opened before it asked the model (P176) stands in the first request, once for all its rounds."""
        def asked(*calls):
            return {"role": "assistant", "content": "", "tool_calls": [{"id": i, "type": "function", "function": {"name": n, "arguments": "{}"}} for i, n in calls]}
        old = [{"role": "system", "content": "x"}, {"role": "user", "content": "виж А"}, asked(("given_1", "read_file")), {"role": "tool", "content": "A"}, {"role": "user", "content": "виж Б"}]
        now = [*old, asked(("given_1", "web_fetch"), ("given_2", "web_fetch")), {"role": "tool", "content": "Б"}]
        turn = [{"path": "/v1/chat/completions", "request": {"stream": True, "messages": m}, "start": 1.0, "end": 2.0,
                 "response": json.dumps({"choices": [{"message": a}]}).encode()}
                for m, a in ((now, {"tool_calls": [{"function": {"name": "web_search", "arguments": "{}"}}]}),
                             ([*now, asked(("c1", "web_search")), {"role": "tool", "content": "В"}], {"content": "Ето."}))]
        self.assertEqual([(t["name"], t.get("by")) for t in exam.way_of(turn)["tools"]], [("web_fetch", "code"), ("web_fetch", "code"), ("web_search", None)])


class Judging(unittest.TestCase):
    def test_what_a_task_must_do(self):
        self.assertEqual(exam.check({"expect": {"tool": "web_search"}}, reply(tools=["web_search"])), [])
        self.assertTrue(exam.check({"expect": {"tool": "web_search"}}, reply(tools=["search_documents"])))
        self.assertEqual(exam.check({"expect": {"by_code": True}}, reply(rounds=0)), [])
        self.assertTrue(exam.check({"expect": {"by_code": True}}, reply(rounds=1)))
        self.assertTrue(exam.check({"expect": {"no_tool": True}}, reply(tools=["web_search"])))
        self.assertTrue(exam.check({"expect": {"answer": "10:00"}}, reply(answer="Добре.")))
        self.assertTrue(exam.check({"expect": {"not_answer": "грешка"}}, reply(answer="Стана ГРЕШКА")))
        self.assertEqual(exam.check({}, reply()), [])

    def test_a_looped_text(self):
        self.assertTrue(exam.looped("Може да си изпънеш краката малко. " * 3))
        self.assertTrue(exam.looped("а" * 6001))
        self.assertFalse(exam.looped("Да. Да. Да. Добра идея е това с кафето."))

    def test_the_lights(self):
        self.assertEqual(exam.light(exam.z_of((14, 80), (52, 80))), "🔴", "the change of P173")
        self.assertEqual(exam.light(exam.z_of((52, 80), (49, 80))), "", "the noise of two exams")
        self.assertEqual(exam.light(exam.z_of((10, 80), (21, 80))), "🟡")
        self.assertEqual(exam.z_of((0, 0), (3, 80)), 0, "nothing before")
        self.assertEqual(exam.z_of((0, 80), (0, 80)), 0)
        self.assertGreater(exam.mean_z([300, 310, 290, 305], [500, 510, 490, 505]), 2.6)
        self.assertEqual(exam.mean_z([1], [2, 3]), 0)


class Reporting(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.meta = {"label": "x", "commit": "abc", "dirty": False, "settings": {"A": "1"}, "prompts": {}, "prompt_overrides": {}, "model": {}, "base": {"b": 1}}

    def snapshot(self, name, answers, **meta):
        d = Path(self.dir.name) / name
        d.mkdir()
        (d / "answers.json").write_text(json.dumps(answers), encoding="utf-8")
        (d / "meta.json").write_text(json.dumps({**self.meta, **meta}), encoding="utf-8")
        return d

    def report(self, new, old):
        with contextlib.redirect_stdout(io.StringIO()):
            return exam.report(new, old)

    def test_the_same_code_is_green(self):
        a = [reply(f"A{i}", f"Отговор {i} тук. {'Как мина?' if i % 2 else 'Чудно.'}") for i in range(40)]
        text = self.report(self.snapshot("n", a), self.snapshot("o", a))
        self.assertIn("🟢 наред", text)
        self.assertEqual(text.count("> преди: "), 6)

    def test_a_drift_an_error_a_wrong_task_and_another_tool_are_seen(self):
        old = [reply(f"A{i}", f"Отговор {i}. Как мина?") for i in range(40)]
        new = [reply(f"A{i}", f"Отговор {i}. Надявам се да мине.") for i in range(38)]
        new += [reply("A38", "", error="no answer"), reply("A39", "Едно и също нещо пак. " * 3)]
        old += [reply("T1", kind="task", rep=r, tools=["web_search"], wrong=[]) for r in (1, 2)] + [reply("T2", kind="task", rep=r, wrong=[]) for r in (1, 2)]
        new += [reply("T1", kind="task", rep=r, tools=["search_documents"], wrong=["no web_search"]) for r in (1, 2)]
        new += [reply("T2", kind="task", rep=1, wrong=[]), reply("T2", kind="task", rep=2, wrong=["x"])]
        text = self.report(self.snapshot("n", new, settings={"A": "2"}, base={"b": 2}), self.snapshot("o", old))
        self.assertIn("🔴 червено", text)
        for part in ["🔴 A38 (повторение 1): грешка: no answer", "🔴 A39 (повторение 1): зациклен текст", "🔴 T1 „въпрос“ сгреши 2 от 2 (преди 0 от 2)",
                     "🟡 T2 „въпрос“ сгреши 1 от 2", "🔴 отговори с въпрос (обикновен разговор): 40 от 40 (100 %) → 0 от 40 (0 %)", "🔴 „Надявам се“",
                     "T1 „въпрос“: web_search → search_documents", "settings: A: 1 → 2", "🟡 снимките са върху различно копие"]:
            self.assertIn(part, text)

    def test_a_long_answer_of_the_code_is_no_loop(self):
        text = self.report(self.snapshot("n", [reply("T11", "а" * 9000, kind="task", rounds=0, wrong=[])]), None)
        self.assertNotIn("зациклен", text)

    def test_a_trial_and_another_exam_are_not_compared_with(self):
        home, exam.HOME = exam.HOME, Path(self.dir.name)
        self.addCleanup(setattr, exam, "HOME", home)
        (exam.HOME / "snapshots").mkdir()
        (exam.HOME / "exam.json").write_text("{}", encoding="utf-8")
        of = exam.digest("{}")
        for name, meta in {"1": {"exam": "full", "list": of}, "2": {"exam": "short", "list": of}, "3": {"exam": "full", "list": "old"},
                           "4": {"exam": "full", "list": of, "trial": True}, "6": {"exam": "full", "list": of}}.items():
            self.snapshot("snapshots/" + name, [], **meta)
        self.assertEqual(exam.last_before("5", "full").name, "1")
        self.assertEqual(exam.last_before("5", "short").name, "2")
        self.assertIsNone(exam.last_before("1", "full"))

    def test_the_first_snapshot_has_nothing_to_be_compared_with(self):
        text = self.report(self.snapshot("n", [reply(f"A{i}") for i in range(3)]), None)
        self.assertIn("първа снимка", text)
        self.assertNotIn("Двойки", text)


class Sources(unittest.TestCase):
    def test_the_clock_the_model_was_told(self):
        day = "Current date: Monday, 2026-12-21 (the time now stands under the user's last message)"
        for text, clock in (("Current date and approximate time: Monday, 2026-12-21, about 09:00", "Monday, 2026-12-21, about 09:00"),
                            (day + " … Ехо\\n\\n[Time now, not from the user: about 09:00.]", "Monday, 2026-12-21, about 09:00"),
                            (day + " … [Note for the answer, not from the user: it is now Monday, 21.12.2026, 09:12.]", "Monday, 2026-12-21"), ("{}", "")):
            self.assertEqual(exam.clock_of(text), clock)

    def test_the_agent_and_the_answers_of_the_code_have_the_clock_of_the_exam(self):
        with tempfile.TemporaryDirectory() as d:
            built = {Path(k).relative_to(exam.REPO).as_posix(): Path(v).read_text(encoding="utf-8") for k, v in exam.exam_sources(Path(d)).items()}
        agent = "internal/agent/"
        self.assertRegex(built[agent + "code_answers.go"], r"Now:\s*promptClock,", "the desk of the reminders")
        self.assertIn("now: promptClock,", built["internal/reminders/runner.go"], "a reminder is not sent by the real clock")
        self.assertIn("package reminders\n", built["internal/reminders/zz_exam_clock.go"])
        self.assertIn("package codeanswers\n", built[agent + "codeanswers/zz_exam_clock.go"])
        for f in (exam.REPO / agent / "codeanswers").glob("*.go"):
            name = f.relative_to(exam.REPO).as_posix()
            if not name.endswith("_test.go"):
                self.assertNotIn("time.Now()", built.get(name, f.read_text(encoding="utf-8")), name)


class Safety(unittest.TestCase):
    """The server of the exam must not reach a person, the live data or money."""

    def test_no_secret_and_no_live_address_goes_to_the_server(self):
        real = exam.env_file
        self.addCleanup(setattr, exam, "env_file", real)
        exam.env_file = lambda: {"TELEGRAM_BOT_TOKEN": "123:abc", "DEEPSEEK_API_KEY": "sk-x", "HF_TOKEN": "hf", "ORACLE_TOKEN": "o" * 40, "PAID_LLM_ENABLED": "true",
                                 "DATABASE_URL": "postgres://live", "FILES_DIR": "D:/live", "LLM_CONTEXT_TOKENS": "49152", "THINK_AHEAD_ENABLED": "true"}
        env = exam.server_env(Path("run"))
        self.assertEqual((env["TELEGRAM_BOT_TOKEN"], env["ORACLE_TOKEN"], env["PAID_LLM_ENABLED"], env["DEEPSEEK_API_KEY"]), ("", "", "false", "exam"))
        self.assertNotIn("HF_TOKEN", env)
        self.assertIn(":5433/lili_exam", env["DATABASE_URL"])
        self.assertTrue(env["FILES_DIR"].startswith("run"))
        self.assertEqual((env["LLM_CONTEXT_TOKENS"], env["THINK_AHEAD_ENABLED"]), ("49152", "true"), "the rest is as live")

    def test_the_list_of_messages_is_not_in_the_repository(self):
        for f in Path(exam.HERE).glob("*"):
            if f.is_file():
                text = f.read_text(encoding="utf-8")
                self.assertIsNone(re.search(r"tg-\d{6,}|[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-", text), f.name)


if __name__ == "__main__":
    unittest.main()
