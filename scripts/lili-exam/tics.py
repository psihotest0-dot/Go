"""The hunter of tics (P174 part 6): the expressions Lili has begun to repeat, found without a list.

An answer gives its expressions once each: the runs of two to four words inside a sentence, and the
single longer words by their stem. Those that stand in many more of the new answers than of the ones
before them are tics. What the person said lately is no tic of hers, and the pieces of one tic
("Надявам се", "се, че", "надявам") are told as one. Pure counting: no model, no network.

Used by exam.py: `tics` on the living chat, and the report of every exam on its two snapshots.
"""
import math
import re
from collections import defaultdict
from dataclasses import dataclass

# Words that say nothing by themselves: an expression of these alone is grammar, not a tic.
EMPTY = set("""а ако аз без би бъде бях в ви вие ви все всеки всичко във г да до докато друг друго е една едни едно един
за защо и из или им има как какво като когато което които кой която към ли ме между мен ми мога може много моя му на над най нас
не него нея ни нито но някак някои някой няма о обаче около от пак по под после почти пред през при с са сам само се
сега си ски след сме смя според сте съм със така такова там те теб тези ти това този тогава той толкова тя тук тя тях у
че ще я бъдат бъдеш си свое своя твоя твоето твоите твой нещо нещата е""".split())
STEM = 5  # letters of a word that make its stem: "спокоен", "спокойна", "спокойствие"
MOST_WORDS = 4
LEAST_COUNT, LEAST_SHARE = 5, 0.12
# Standard errors. High, because thousands of expressions are compared at once: with the answers
# shuffled, so that nothing has changed, it names fewer than one in a hunt (README.md).
RISE = 3.5
SAME = 0.6  # the part of the answers two expressions must share to be pieces of one tic
LEAST_ANSWERS = 20
OFTEN = 0.2


@dataclass
class Tic:
    text: str
    new: int
    of_new: int
    old: int
    of_old: int
    z: float
    example: str = ""

    @property
    def is_word(self):
        """One word and not an expression: often only what the talk was about."""
        return self.text.endswith("…")


def words(text):
    return re.findall(r"\w+", text.lower())


def sentences(text):
    return [p for p in re.split(r"[.!?…:;\n]+|\s[–—-]\s", text) if re.search(r"\w", p)]


def stem(word):
    return word[:STEM]


def telling(word):
    return len(word) > 2 and word not in EMPTY


def expressions(answer, said=""):
    """The expressions of one answer; said is what the person wrote lately."""
    his = {stem(w) for w in words(said) if telling(w)}
    found = set()
    for sentence in sentences(answer):
        w = words(sentence)
        for i in range(len(w)):
            if len(w[i]) > STEM and telling(w[i]) and stem(w[i]) not in his:
                found.add((stem(w[i]) + "…",))
            for n in range(2, MOST_WORDS + 1):
                run = w[i:i + n]
                if len(run) == n and any(telling(x) and stem(x) not in his for x in run):
                    found.add(tuple(run))
            # "Има нещо": a beginning is heard also when its words are empty.
            if i == 0 and len(w) > 1:
                found.add(tuple(w[:2]))
    return found


def rise(a, n, b, m):
    """How far the share a of n is above the share b of m, in standard errors."""
    p = (a + b) / (n + m)
    se = math.sqrt(p * (1 - p) * (1 / n + 1 / m))
    return (a / n - b / m) / se if se else 0.0


def where(answers):
    """expression -> the numbers of the answers it stands in; answers are pairs (answer, said)."""
    places = defaultdict(set)
    for i, (answer, said) in enumerate(answers):
        for e in expressions(answer, said):
            places[e].add(i)
    return places


def pieces(candidates):
    """One name for the pieces of the same tic: the longest that stands in nearly as many answers."""
    groups = []
    for e, at, z in sorted(candidates, key=lambda c: (-len(c[1]), -len(c[0]), c[0])):
        for g in groups:
            first = g[0]
            if len(at & first[1]) >= SAME * min(len(at), len(first[1])) and akin(e, first[0]):
                g.append((e, at, z))
                break
        else:
            groups.append([(e, at, z)])
    out = []
    for g in groups:
        most = len(g[0][1])
        out.append(max((c for c in g if len(c[1]) >= 0.85 * most), key=lambda c: (len(c[0]), len(c[1]), c[0])))
    return out


def akin(a, b):
    """Whether two expressions share a word (by its stem)."""
    return bool({stem(w.rstrip("…")) for w in a} & {stem(w.rstrip("…")) for w in b})


def hunt(new, old):
    """The tics of the new answers against the old ones, the most risen first; None: too few answers."""
    if len(new) < LEAST_ANSWERS or len(old) < LEAST_ANSWERS:
        return None
    now, before = where(new), where(old)
    risen = []
    for e, at in now.items():
        if len(at) < LEAST_COUNT or len(at) < LEAST_SHARE * len(new):
            continue
        z = rise(len(at), len(new), len(before.get(e, ())), len(old))
        if z >= RISE:
            risen.append((e, at, z))
    tics = [Tic(" ".join(e), len(at), len(new), len(before.get(e, ())), len(old), z, example(e, new[max(at)][0])) for e, at, z in pieces(risen)]
    return sorted(tics, key=lambda t: (t.old / t.of_old - t.new / t.of_new, t.text))


def habits(new, old):
    """The expressions that stand in a fifth of the new answers and stood in as many before: no news,
    but heard every day. The most frequent first."""
    now, before = where(new), where(old)
    often = [(e, at, 0.0) for e, at in now.items()
             if len(e) > 1 and len(at) >= OFTEN * len(new) and sum(map(telling, e)) and rise(len(at), len(new), len(before.get(e, ())), len(old)) < RISE]
    tics = [Tic(" ".join(e), len(at), len(new), len(before.get(e, ())), len(old), z, example(e, new[max(at)][0])) for e, at, z in pieces(often)]
    return sorted(tics, key=lambda t: (-t.new, t.text))


def holds(expression, answer):
    """Whether an answer says the expression (as Tic.text writes it), whoever said it first."""
    return tuple(expression.split()) in expressions(answer)


def example(expression, answer):
    """The sentence of the answer that says the expression."""
    text = " ".join(expression)
    return next((s.strip() for s in sentences(answer) if holds(text, s)), "")
