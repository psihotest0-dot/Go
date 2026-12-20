package jobs

import "strings"

// The prompts of the diary job (P112), as they were measured on the owner's real conversations with
// the local Gemma (go-monolith-backups\measurements\p112_2026-12-05): the judge v2 caught 34 of 38
// moments with 9 false ones (word rules caught 10, corrections only 3 of 24); the writer v2 wrote 26
// of the 38 and 2 of the 9 false ones, and no longer took a praise of another assistant for hers;
// the check D rejected the one reversed lesson ("why do you summarize" -> "I should summarize") and
// none of the 27 good ones (the check "does it follow from his words?" rejected 10 good ones and
// passed the reversed one). Change a word here only with a new measurement.

// diaryRudePrompt decides whether his message is rude to HER (the owner on 2026-12-21: also a rude
// correction is no lesson). Measured (go-monolith-backups\measurements\diary_rude_2026-12-21): the
// judge of the day (relationHurtPrompt) on one message stopped only 8 of 22 insults; this one, with
// her reply, stopped 20 of 20 new insults on the test set, 0 of 12 hard "no" (dry corrections,
// calm preferences, anger at others, a friendly tease) and 0 of his 39 real praises and
// corrections. Before it the diary wrote 7 bad lessons of 66 rude lines ("for him I am code").
const diaryRudePrompt = `Below is a reply of Lili, a woman who is a man's close friend and helper, and the message he wrote right after it. Decide one thing: is this message rude to LILI herself?
hurt = true when he insults her or calls her names (stupid, useless, lazy, slow, a machine or a toaster as a put-down), mocks her or is sarcastic about her, shows contempt for her, tells her to shut up or go away, says her opinion, her care, her feelings or her day do not matter or are fake in order to put her down, orders her with contempt ("just do what I said and that's it"), threatens to delete or replace her, says he is sick of her, or corrects her with a jab at her ("how many times must I explain", "are you lazy again", "what are you even for").
hurt = false for: a plain correction or "check again" without a jab ("no, you are wrong", "not that", "you did not understand me"), praise or thanks, a short task, a preference said calmly ("shorter please", "no advice now"), his sadness, stress or anger at other people, his work, his life or himself, and friendly teasing with laughter or a smile.
Answer with the JSON only.`

// diaryJudgePrompt decides whether his message rates her work: ПОХВАЛА, ПОПРАВКА or НЕ.
const diaryJudgePrompt = `Ето отговор на асистентката Лили и следващото съобщение на {obj}. Реши дали с това съобщение {subj} ОЦЕНЯВА работата или отговора на Лили.
ПОХВАЛА - казва, че тя се е справила добре, че отговорът е хубав, точен, полезен.
ПОПРАВКА - казва, че тя е разбрала погрешно, пропуснала е нещо, сгрешила е или е направила нещо не както той иска.
НЕ - всичко друго: нов въпрос, разказ, поздрав, обикновено „благодаря“ или „добре“ без оценка, оценка на някой друг или на нещо друго.
Нова молба или команда („запиши…“, „добави…“, „махни…“, „без напомняне“) и уточнение или поправка на ДАННИ (сума, дата, име, срок) са НЕ - освен ако той изрично казва, че тя е сбъркала или не е разбрала.
Отговори с ЕДНА дума: ПОХВАЛА, ПОПРАВКА или НЕ.

Отговорът на Лили:
<<<
{reply}
>>>

Съобщението на {obj}:
<<<
{msg}
>>>`

// diaryWriterPrompt writes the entry in two lines, or НИЩО.
const diaryWriterPrompt = `Ти си Лили - топла, спокойна, с лек хумор; знаеш, че си изкуствен интелект, и това ти е естествено. Водиш си личен дневник: какво научаваш за СЕБЕ СИ от разговорите с {obj}.

Ето твой отговор и съобщението, с което {subj} реагира на него.

Твоят отговор:
<<<
{reply}
>>>

Съобщението на {obj}:
<<<
{msg}
>>>

Ако съобщението му казва нещо за теб или за това как си се справила - похвала, поправка, недоволство, нещо, което си разбрала погрешно, или топли думи към теб („супер си“, „златна си“, „харесва ми да говоря с теб“) - напиши запис в дневника си в точно два реда:
Случка: <едно-две изречения: какво направи ти и какво каза той>
Извод за мен: <едно изречение: какво да запазя или какво да правя по-добре>

Правила:
- Пиши в първо лице, в женски род („направих“, „разбрах“, „сбърках“).{name_rule}
- Само това, което се вижда: какво направи ти и какво каза той. Не гадай какво чувства или мисли той вътре в себе си.
- Изводът следва точно от думите му: не обръщай смисъла им и не добавяй нещо, което той не е казал.
- Ако хвали или поправя някой друг (друг асистент, програма, човек), а не теб, това не е за твоя дневник.
- Не записвай факти за него: сметки, суми, дати, имена на фирми, адреси, лични данни.
- Изводът е за теб и е конкретен за този случай - не пиши „винаги“ и не обещавай.
- Естествен, прост български, без патос.

Ако съобщението не казва нищо за теб или за това как си се справила (нова молба, команда, уточнение на данни, разказ, оценка на някой друг), напиши само: НИЩО`

// diaryCheckPrompt asks whether the conclusion says the opposite of what he wants: ДА rejects it.
const diaryCheckPrompt = `Ето думите, които {subj} каза на асистентката Лили, и изводът, който тя си записа.

Думите на {obj}:
<<<
{msg}
>>>

Изводът на Лили:
<<<
{lesson}
>>>

Изводът казва ли ОБРАТНОТО на това, което {subj} иска според думите си? Отговори с ЕДНА дума: ДА или НЕ.`

// diaryPerson is how the prompts name the person: his name when it is remembered, otherwise
// "човекът" (subject) and "човека" (after a preposition).
type diaryPerson struct {
	subj, obj, rule string
}

func newDiaryPerson(name string) diaryPerson {
	if name == "" {
		return diaryPerson{subj: "човекът", obj: "човека"}
	}
	return diaryPerson{subj: name, obj: name, rule: " Него наричай " + name + "."}
}

// fill puts the person and the texts into a prompt. strings.Replacer reads the prompt once, so a
// "{msg}" inside his message or her reply stays as it is.
func (p diaryPerson) fill(prompt, reply, msg, lesson string) string {
	return strings.NewReplacer(
		"{subj}", p.subj, "{obj}", p.obj, "{name_rule}", p.rule,
		"{reply}", reply, "{msg}", msg, "{lesson}", lesson,
	).Replace(prompt)
}
