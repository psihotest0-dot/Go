package claims

import (
	"regexp"
	"strings"
)

// The model says it saved a bill or set a reminder; it has no tool for either. In the Flet chat of
// 2026-11-25 (16:52-17:06) it answered "добавям датата 15.09.2027…", "актуализирам сумата на 87,00
// евро…", "ще те напомня точно една седмица преди…", "Записах в базата, че наемът…" - and no bill
// and no reminder were kept: the code keeps them, after the "да" to a proposal of its own
// (codeanswers/bill.go, codeanswers/reminder.go). The day before it promised "Ще ти напомням за тях" with no
// reminders at all. Such an answer gets a line under it that says so and how to do it.

// BillCorrection goes under such an answer.
const BillCorrection = "⚠️ Поправка: в този отговор нищо не е записано — нито сметка, нито напомняне. Тях ги записва кодът след „да“ на " +
	"неговото предложение: за напомняне напиши „напомни ми на … да …“, за сметка — качи я пак или „запиши, че всеки месец на … плащам … € на …“."

var (
	// billClaimWords: a bill or a reminder said to be saved, changed or to come.
	billClaimWords = regexp.MustCompile(`(?i)(?:` +
		`(?:записах|запазих|съхраних)\s+(?:\p{L}+\s+){0,6}?в\s+(?:базата|системата|сметките)|` +
		`ще\s+(?:(?:ти|те|ви)\s+)?напомн|напомнянето\s+ще|ще\s+те\s+предупредя|` +
		`ще\s+(?:получиш|получаваш)\s+(?:\p{L}+\s+){0,2}?(?:напомн|известие|известия|съобщение)|` +
		`(?:добавям|добавих|актуализирам|актуализирах|променям|промених|обнових|обновявам)\s+(?:\p{L}+\s+){0,3}?(?:срок|сума|дата|данни)\p{L}*|` +
		// "Махнах напомнянето за …", "Върнах напомнянето…", "Записах ✅ Промених напомнянето…",
		// "Ще променя напомнянето…" (2026-12-01 and 12-05): a reminder changed by words alone.
		// "Махам", "премествам" and the like: the same said as being done now (P179, 2026-12-22).
		`(?:махнах|премахнах|изтрих|отмених|спрях|върнах|възстанових|промених|смених|преместих|поправих|обнових|нагласих|настроих|записах|добавих|създадох|включих|изключих|` +
		`махам|премахвам|изтривам|отменям|спирам|променям|сменям|премествам|отлагам|отложих|нагласям|настройвам|записвам|добавям|създавам)\s+(?:\p{L}+\s+){0,3}?напомнян|` +
		`ще\s+(?:(?:го|я|ги)\s+)?(?:махна|премахна|изтрия|върна|възстановя|променя|сменя|преместя|поправя|нагласям|настроя)\s+(?:\p{L}+\s+){0,2}?напомнян|` +
		`напомнянето\s+(?:\p{L}+\s+){0,3}?(?:е|беше)\s+(?:върнато|възстановено|записано|махнато|премахнато|изтрито|отменено|променено|преместено|поправено)` +
		`)`)
	// billClaimDone / billClaimObject: in a turn that called no tool, "Добавих наема… Вече е включен в
	// списъка ти", "Готово, промених статуса му" (2026-11-25, 17:37-17:40): a change of the bills
	// said to be done. With a tool called the same words may be true of a file.
	billClaimDone   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:добавих|включих|промених|записах|запазих|обнових|отбелязах|маркирах|отразих)(?:[^\p{L}]|$)`)
	billClaimObject = regexp.MustCompile(`(?i)(?:сметк|наем|плащан|разход|списъ|статус|баз[аи])`)
	// notedClaim / notedWhen: "Записах го — утре в 9:00 си на зъболекар" with no tool called and
	// nothing kept (2026-12-21): something with a day or an hour is said to be noted.
	notedClaim = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(не\s+)?(?:записах|отбелязах|запазих|добавих)\s+(?:си\s+)?(?:го|я|ги|това|часа|часът|срещата|датата)(?:[^\p{L}]|$)`)
	notedWhen  = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:днес|довечера|утре|вдругиден|понеделник|вторник|сряда|четвъртък|петък|събота|неделя|\d{1,2}[:.]\d{2}|\d{1,2}\s+(?:часа|ч\.)|` +
		`\d{1,2}(?:-\p{L}{1,3})?\s+(?:януари|февруари|март|април|май|юни|юли|август|септември|октомври|ноември|декември))(?:[^\p{L}\p{N}]|$)`)
	// movedClaim: "Готово, преместих го за 11:00" with nothing moved (P179, 2026-12-22). The group is a
	// "не" before it.
	movedClaim = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(не\s+)?(?:(?:преместих|премествам|отложих|отлагам|промених|променям|смених|сменям|нагласих|настроих)\s+(?:го|я|ги)|(?:го|я|ги)\s+(?:преместих|премествам|отложих|промених|смених|нагласих|настроих))(?:[^\p{L}]|$)`)
	// tellClaim: "ще те събудя точно в 7:00", "ще ти пиша след два часа" - she writes at no hour of her own.
	tellClaim = regexp.MustCompile(`(?i)(?:^|[^\p{L}])ще\s+(?:те\s+[„"]?(?:събудя|извикам|известя|уведомя)|ти\s+(?:пиша|кажа|звънна|сигнализирам|изпратя\s+(?:съобщение|известие)))(?:[^\p{L}]|$)`)
	// hourSaid: "7:00", "в 7", "след два часа".
	hourSaid = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:\d{1,2}:\d{2}|(?:в|за|към|след)\s+(?:точно\s+)?(?:\d{1,2}|(?:един|една|два|две|три|четири|пет|десет|половин)\s+(?:минут|час)\p{L}*))(?:[^\p{L}\p{N}]|$)`)
	// allNoted: "Всичко е записано правилно" (the replay of 2026-12-21).
	allNoted = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:всичко|вече)\s+е\s+записано(?:[^\p{L}]|$)`)
	// thingReminds: a thing that reminds of another, and not she: "ароматът на фурната ще те напомня, че е
	// време за обяд" got the correction under it (P176, group 3, 2026-12-23). The groups: the word before the
	// noun, and the noun.
	thingReminds = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(\p{L}+)\s+)?(\p{L}+(?:ът|ят|та|то)|това|която|който|което|които)(?:\s+(?:на|от|в|във|с|със|за)\s+\p{L}+(?:\s+\p{L}+)?)?\s+ще\s+(?:(?:ти|те|ви|го)\s+)?напомн`)
	// billClaimOffer: the sentence offers or asks ("ако искаш, ще ти напомня").
	billClaimOffer = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ако|искаш\s+ли|желаеш\s+ли|if)(?:[^\p{L}]|$)`)
)

// notThings are the nouns thingReminds takes for a thing: the hour at which she will remind him, and what
// she could mean herself by.
var notThings = map[string]bool{"денят": true, "часът": true, "моментът": true, "срокът": true, "сутринта": true, "вечерта": true, "нощта": true,
	"седмицата": true, "времето": true, "датата": true, "кодът": true, "системата": true, "календарът": true, "телефонът": true, "сървърът": true,
	"приложението": true, "напомнянето": true, "ботът": true}

// beforeAnObject are the prepositions: "преди срещата ще ти напомня" is she.
var beforeAnObject = map[string]bool{"на": true, "от": true, "в": true, "във": true, "с": true, "със": true, "за": true, "преди": true, "след": true,
	"до": true, "към": true, "при": true, "около": true, "по": true, "през": true}

// aThingReminds tells whether what reminds him in the sentence is a thing.
func aThingReminds(sentence string) bool {
	m := thingReminds.FindStringSubmatch(sentence)
	return m != nil && !beforeAnObject[strings.ToLower(m[1])] && !notThings[strings.ToLower(m[2])]
}

// BillOrReminder tells whether an answer of the model says a bill or a reminder was kept or
// changed, or that a reminder will come; toolCalled widens nothing, it narrows: the words of a done
// change count only in a turn without a tool. A plain filter: a false alarm is a line under the answer.
func BillOrReminder(answer string, toolCalled bool) bool {
	return !toolCalled && NotedFor(answer) || billOrReminder(answer, toolCalled)
}

// OnlyNotedFor tells whether "Записах го – 14 януари в 15:30" is all that an answer says to be kept.
func OnlyNotedFor(answer string) bool { return NotedFor(answer) && !billOrReminder(answer, false) }

func billOrReminder(answer string, toolCalled bool) bool {
	for _, sentence := range sentenceEnd.Split(strings.TrimSpace(answer), -1) {
		if billClaimOffer.MatchString(sentence) {
			continue
		}
		if billClaimWords.MatchString(sentence) && !aThingReminds(sentence) {
			return true
		}
		if !toolCalled && billClaimDone.MatchString(sentence) && billClaimObject.MatchString(sentence) {
			return true
		}
	}
	return !toolCalled && (AtAnHour(answer) || allNoted.MatchString(answer))
}

// AtAnHour tells whether a sentence of the answer says, with an hour in it, that something was moved, or
// that she will write or wake him.
func AtAnHour(answer string) bool {
	for _, sentence := range sentenceEnd.Split(answer, -1) {
		if !hourSaid.MatchString(sentence) {
			continue
		}
		if m := movedClaim.FindStringSubmatch(sentence); m != nil && m[1] == "" {
			return true
		}
		if at := tellClaim.FindStringIndex(sentence); at != nil && !offeredBefore(sentence[:at[0]]) {
			return true
		}
	}
	return false
}

// Noted tells whether an answer says "Записах го" of something with no day and no hour: with no
// tool called it can only be meant as a memory (agent/claim_memory.go). With a day or an hour it is
// a reminder that was not made (BillOrReminder).
func Noted(answer string) bool {
	if BillOrReminder(answer, false) || MentionsFile(answer) {
		return false
	}
	for _, m := range notedClaim.FindAllStringSubmatch(answer, -1) {
		if m[1] == "" {
			return true
		}
	}
	return false
}

// NotedFor tells whether the answer says that something was noted, with a day or an hour in the same line.
func NotedFor(answer string) bool {
	for _, line := range strings.Split(answer, "\n") {
		if m := notedClaim.FindStringSubmatch(line); m != nil && m[1] == "" && notedWhen.MatchString(line) {
			return true
		}
	}
	return false
}
