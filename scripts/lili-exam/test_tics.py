"""The hunter of tics: invented sentences only. py -X utf8 scripts/lili-exam/test_tics.py"""
import contextlib
import io
import random
import unittest
from unittest import mock

import exam
import tics

NAMES = "река гора мост кула лодка пясък вятър камък остров фенер градина покрив улица прозорец".split()
VERBS = "чака спи расте блести мълчи шепти гори".split()


def plain(n, seed=1):
    """Answers that have nothing in common but chance."""
    rnd = random.Random(seed)
    return [(f"{rnd.choice(NAMES)} {rnd.choice(VERBS)} {rnd.choice(NAMES)}. {rnd.choice(NAMES)} {rnd.choice(VERBS)}", "") for _ in range(n)]


def with_tic(answers, tic, every):
    return [(f"{a}. {tic}" if i % every == 0 else a, said) for i, (a, said) in enumerate(answers)]


class Expressions(unittest.TestCase):
    def test_runs_of_words_inside_a_sentence(self):
        found = tics.expressions("Синята лодка плава. Вятърът мълчи")
        self.assertIn(("синята", "лодка", "плава"), found)
        self.assertIn(("вятър…",), found)
        self.assertNotIn(("плава", "вятърът"), found, "not over the end of a sentence")
        self.assertNotIn(("лодка…",), found, "a word no longer than its stem is not taken alone")

    def test_grammar_is_no_expression_but_a_beginning_is(self):
        found = tics.expressions("Има нещо в това да се върнеш")
        self.assertIn(("има", "нещо"), found)
        self.assertNotIn(("в", "това"), found)
        self.assertNotIn(("нещо", "в", "това"), found)

    def test_what_he_said_is_not_her_tic(self):
        self.assertNotIn(("балко…",), tics.expressions("Балконът те чака", said="Боядисвам балкона"))
        self.assertNotIn(("на", "балкона"), tics.expressions("Ела на балкона", said="Боядисвам балкона"))
        self.assertIn(("на", "балкона"), tics.expressions("Ела на балкона"))


class Hunting(unittest.TestCase):
    def test_a_new_tic_is_found_once_and_whole(self):
        found = tics.hunt(with_tic(plain(40), "Топло ми става от думите ти", 3), plain(200, 2))
        self.assertEqual([t.text for t in found if not t.is_word], ["топло ми става от"])
        t = found[0]
        self.assertEqual((t.new, t.of_new, t.old, t.of_old), (14, 40, 0, 200))
        self.assertEqual(t.example, "Топло ми става от думите ти")

    def test_one_stem_in_many_shapes(self):
        shapes = ["топлина", "топлите", "топлинка"]
        new = [(f"{a}. {shapes[i % 3]}" if i % 2 else a, s) for i, (a, s) in enumerate(plain(40))]
        self.assertEqual([(t.text, t.new, t.is_word) for t in tics.hunt(new, plain(200, 2))], [("топли…", 20, True)])

    def test_two_tics_stay_two(self):
        new = with_tic(with_tic(plain(40), "Топло ми става", 3), "Луната свети днес", 4)
        self.assertEqual([t.text for t in tics.hunt(new, plain(200, 2)) if not t.is_word], ["топло ми става", "луната свети днес"], "the most risen first")
        together = with_tic(plain(40), "Топло ми става. Луната свети днес", 3)
        self.assertEqual({t.text for t in tics.hunt(together, plain(200, 2)) if not t.is_word}, {"топло ми става", "луната свети днес"},
                         "in the same answers, but no word in common")

    def test_an_old_habit_is_no_news(self):
        new, old = with_tic(plain(40), "Топло ми става", 3), with_tic(plain(200, 2), "Топло ми става", 3)
        self.assertEqual(tics.hunt(new, old), [])
        self.assertEqual([t.text for t in tics.habits(new, old)], ["топло ми става"])
        self.assertEqual(tics.habits(new, plain(200, 2)), [], "a new one is told among the new ones")

    def test_a_few_times_is_no_tic(self):
        new = [(f"{a}. Топло ми става" if i < 4 else a, s) for i, (a, s) in enumerate(plain(40))]
        self.assertEqual(tics.hunt(new, plain(400, 2)), [])

    def test_nothing_changed_nothing_found(self):
        pool, rnd, found = with_tic(plain(260), "Топло ми става", 6), random.Random(3), 0
        for _ in range(20):
            rnd.shuffle(pool)
            found += len(tics.hunt(pool[:40], pool[40:]))
        self.assertLessEqual(found, 5)

    def test_too_few_answers_to_say(self):
        self.assertIsNone(tics.hunt(plain(19), plain(200)))
        self.assertIsNone(tics.hunt(plain(40), plain(19)))


class Telling(unittest.TestCase):
    def rows(self, answers):
        return [{"day": f"2001-01-{1 + i // 10:02d}", "answer": a, "said": s or None} for i, (a, s) in enumerate(answers)]

    def test_the_living_chat(self):
        text = exam.tics_text(self.rows(plain(120, 2) + with_tic(plain(40), "Топло ми става от думите ти", 2)), 40)
        self.assertIn("Последните 40 отговора в разговор (2001-01-13 – 2001-01-16) срещу 120 преди тях.", text)
        self.assertIn("Започнала е да повтаря:\n   50 %  топло ми става от   (по 40 отговора: 0 → 0 → 0 → 50 %)", text)
        self.assertNotIn("Отзвучава", text)
        gone = exam.tics_text(self.rows(with_tic(plain(120, 2), "Топло ми става от думите ти", 2) + plain(40)), 40)
        self.assertIn("Отзвучава:", gone)
        self.assertNotIn("Започнала", gone)
        self.assertIn("Нищо ново.", exam.tics_text(self.rows(plain(160)), 40))
        self.assertIn("Малко отговори", exam.tics_text(self.rows(plain(50)), 40))

    def test_as_it_was_on_a_day(self):
        rows = self.rows(plain(160))
        with mock.patch.object(exam, "living_talk", return_value=rows), contextlib.redirect_stdout(io.StringIO()) as out:
            exam.living_tics(mock.Mock(until="2001-01-10", answers=40))
            exam.living_tics(mock.Mock(until="2000-01-01", answers=40))
        self.assertIn("(2001-01-07 – 2001-01-10) срещу 60 преди", out.getvalue())
        self.assertIn("Няма отговори.", out.getvalue())

    def test_the_report_of_an_exam(self):
        def snapshot(answers):
            return [{"answer": a, "q": s} for a, s in answers]
        yellow = []
        body = "\n".join(exam.repeated(snapshot(with_tic(plain(100), "Топло ми става", 3)), snapshot(plain(100, 2)), yellow))
        self.assertIn("| ↑ топло ми става | 0 от 100 (0 %) | 34 от 100 (34 %) |", body)
        self.assertEqual(yellow, ["нов израз „топло ми става“: 0 от 100 (0 %) → 34 от 100 (34 %)"])

        yellow = []
        body = "\n".join(exam.repeated(snapshot(plain(100)), snapshot(with_tic(plain(100, 2), "Топло ми става", 3)), yellow))
        self.assertIn("| ↓ топло ми става | 34 от 100 (34 %) | 0 от 100 (0 %) |", body)
        self.assertEqual(yellow, [], "a tic that went is no warning")

        yellow = []
        exam.repeated(snapshot(with_tic(plain(100), "Надявам се да греят", 3)), snapshot(plain(100, 2)), yellow)
        self.assertEqual(yellow, [], "a phrase of the list has its light in the table")
        words = [(f"{a}. {('топлина', 'топлите', 'топлинка')[i % 3]}" if i % 2 else a, s) for i, (a, s) in enumerate(plain(100))]
        self.assertIn("↑ топли…", "\n".join(exam.repeated(snapshot(words), snapshot(plain(100, 2)), yellow)))
        self.assertEqual(yellow, [], "a single word may be only the subject")
        self.assertIn("Нищо ново.", exam.repeated(snapshot(plain(100)), snapshot(plain(100)), yellow))
        self.assertEqual(exam.repeated(snapshot(plain(10)), snapshot(plain(100)), yellow), [])


if __name__ == "__main__":
    unittest.main()
