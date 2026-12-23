package reminders

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTheDaysWrittenInAText(t *testing.T) {
	now := at(2026, 12, 23, 20, 0)
	for text, want := range map[string][]string{
		"КАМЕННИ ПТИЦИ\n16 ЯНУАРИ 2027, ПЕТЪК\n20:00 ЧАСА":           {"2027-01-16"},
		"на 28.12 от 16 до 18 часа, отваряме на 6 януари":            {"2026-12-28", "2027-01-06"},
		"концертът е на 16 януари 2027, а билетите са за 16.01.2027": {"2027-01-16"},
		"купено на 01.12.2026, важи до 23.12.2026":                   {"2026-12-23"},
		"Ihr Termin ist am 14.01.2027 um 10:30 Uhr":                  {"2027-01-14"},
		"Билети: 12 € предварително, 15 € на входа":                  nil,
	} {
		var got []string
		for _, d := range WrittenDays(text, now, Location()) {
			got = append(got, d.String())
		}
		assert.Equal(t, want, got, text)
	}
}

func TestAMessageThatSaysHowOften(t *testing.T) {
	for _, yes := range []string{"напомняй ми всеки ден в 9", "ВСЯКА СЕДМИЦА", "само веднъж"} {
		assert.True(t, SaysHowOften(yes), yes)
	}
	for _, no := range []string{"напомни ми за концерта предния ден в 18", "утре в 9"} {
		assert.False(t, SaysHowOften(no), no)
	}
}

func TestWhatTheCodeReadsInTheWords(t *testing.T) {
	// Tuesday, 24.11.2026, 20:41.
	now := at(2026, 11, 24, 20, 41)
	day := func(y int, m time.Month, d int) *Day { return &Day{y, m, d} }
	minute := func(h, m int) *int { v := h*60 + m; return &v }
	cases := []struct {
		msg     string
		day     *Day
		minute  *int
		fromNow time.Duration
	}{
		{"напомни ми утре в 9 да платя тока", day(2026, 11, 25), minute(9, 0), 0},
		{"напомни ми в петък в 18:30 за срещата", day(2026, 11, 27), minute(18, 30), 0},
		{"напомни ми във вторник да звънна", day(2026, 12, 1), nil, 0},
		{"напомни ми вдругиден", day(2026, 11, 26), nil, 0},
		{"напомни ми довечера в 10 да изнеса боклука", day(2026, 11, 24), minute(22, 0), 0},
		{"напомни ми в 8 сутринта", nil, minute(8, 0), 0},
		{"напомни ми след 20 минути да спра фурната", nil, nil, 20 * time.Minute},
		{"напомни ми след 2 часа", nil, nil, 2 * time.Hour},
		{"напомни ми след час", nil, nil, time.Hour},
		{"напомни ми след половин час", nil, nil, 30 * time.Minute},
		{"на 12.03 е рожденият ден на мама", day(2027, 3, 12), nil, 0},
		{"рожденият ден на мама е на 12 март", day(2027, 3, 12), nil, 0},
		{"на 5.12.2026 в 14:00 имам час при зъболекаря", day(2026, 12, 5), minute(14, 0), 0},
		// "в 9.05" is an hour, not the 9th of May.
		{"напомни ми утре в 9.05", day(2026, 11, 25), minute(9, 5), 0},
		{"в сряда в 6 и половина сутринта ми напомни за прегледа", day(2026, 11, 25), minute(6, 30), 0},
		{"напомни ми в 7 и четвърт вечерта", nil, minute(19, 15), 0},
		// "2 часа" after "след" is no hour of the day, "5 март" no hour either.
		{"всеки понеделник в 8 да проверя пощата", day(2026, 11, 30), minute(8, 0), 0},
	}
	for _, c := range cases {
		t.Run(c.msg, func(t *testing.T) {
			r := Read(c.msg, now, berlin)
			assert.Equal(t, c.day, r.Day, "day")
			assert.Equal(t, c.minute, r.Minute, "minute")
			assert.Equal(t, c.fromNow, r.FromNow, "from now")
		})
	}
}

func TestADateAfterOtIsTheOneBeingLeft(t *testing.T) {
	// 2026-12-08, 11:03: the owner moved the dentist, and the old date was proposed again.
	now := at(2026, 12, 8, 11, 3)
	msg := "промени напомнянето за зъболекаря от 11.01.2027 на 22.12.2026 в 9:00 часа"
	r := Read(msg, now, berlin)
	require.NotNil(t, r.Day)
	assert.Equal(t, Day{2026, 12, 22}, *r.Day)
	// The model read it the same wrong way; the code's day wins.
	f := Fields{IsReminder: true, Text: "час за зъболекар", Date: "2027-01-11", Time: "09:00", TimeGiven: true, Repeat: "none"}
	d, problem := Build(f, msg, now, berlin, 0)
	require.Empty(t, problem)
	assert.Equal(t, at(2026, 12, 22, 9, 0), d.Next)

	// Written with the month: the same.
	r = Read("премести го от 3 март на 10 март", now, berlin)
	require.NotNil(t, r.Day)
	assert.Equal(t, Day{2027, 3, 10}, *r.Day)
	// One date after "от" is still the date ("от 18.01.2027 имам час" names the day of the hour).
	r = Read("напомни ми, че от 18.01.2027 започвам работа", now, berlin)
	require.NotNil(t, r.Day)
	assert.Equal(t, Day{2027, 1, 18}, *r.Day)
	// Two dates, none after "от": the first.
	r = Read("на 14.12 съм на скенер, а на 20.12 на контролен", now, berlin)
	require.NotNil(t, r.Day)
	assert.Equal(t, Day{2026, 12, 14}, *r.Day)
	// The order of the text, whichever way each date is written.
	r = Read("на 14.12 съм на скенер, а на 20 декември на контролен", now, berlin)
	require.NotNil(t, r.Day)
	assert.Equal(t, Day{2026, 12, 14}, *r.Day)
}

func TestTheCodeCorrectsTheDayTheModelGotWrong(t *testing.T) {
	now := at(2026, 11, 24, 20, 41)
	// The model took "в петък" for Thursday.
	f := Fields{IsReminder: true, Text: "да взема колата от сервиза", Date: "2026-11-26", Time: "10:00", TimeGiven: true, Repeat: "none"}
	d, problem := Build(f, "напомни ми в петък в 10 да взема колата от сервиза", now, berlin, 0)
	require.Empty(t, problem)
	assert.Equal(t, at(2026, 11, 27, 10, 0), d.Next)
	assert.Equal(t, []string{"date"}, d.Corrected)
}

func TestTheCodeAddsTheMinutesItself(t *testing.T) {
	now := at(2026, 11, 24, 20, 41).Add(17 * time.Second)
	f := Fields{IsReminder: true, Text: "да спра фурната", Date: "2026-11-24", Time: "21:00", MinutesFromNow: 20, Repeat: "none"}
	d, problem := Build(f, "напомни ми след 20 минути да спра фурната", now, berlin, 0)
	require.Empty(t, problem)
	assert.Equal(t, at(2026, 11, 24, 21, 2), d.Next)
}

func TestAnEveningHourTheModelTookFromTheWordsIsKept(t *testing.T) {
	now := at(2026, 11, 24, 10, 0)
	// "в 8" with "да гледам мача" at ten in the morning: the model said 20:00, the code read 8.
	f := Fields{IsReminder: true, Text: "да гледам мача", Date: "2026-11-24", Time: "20:00", TimeGiven: true, Repeat: "none"}
	d, problem := Build(f, "напомни ми в 8 да гледам мача", now, berlin, 0)
	require.Empty(t, problem)
	assert.Equal(t, at(2026, 11, 24, 20, 0), d.Next)
	assert.Empty(t, d.Corrected)
}

// The code review of 2026-11-27: the model's hour twelve hours after the code's was kept even when
// the person had named the half of the day.
func TestTheHalfOfTheDayThePersonNamedWinsOverTheModel(t *testing.T) {
	now := at(2026, 11, 24, 20, 41)
	f := Fields{IsReminder: true, Text: "да взема лекарството", Date: "2026-11-25", Time: "20:00", TimeGiven: true, Repeat: "none"}
	d, problem := Build(f, "напомни ми утре в 8 сутринта да взема лекарството", now, berlin, 0)
	require.Empty(t, problem)
	assert.Equal(t, at(2026, 11, 25, 8, 0), d.Next)
	assert.Contains(t, d.Corrected, "time")

	// The evening named, and a model that says the morning: the evening.
	f.Time = "08:00"
	d, problem = Build(f, "напомни ми утре в 8 вечерта да взема лекарството", now, berlin, 0)
	require.Empty(t, problem)
	assert.Equal(t, at(2026, 11, 25, 20, 0), d.Next)
}

func TestAnHourThatPassedTodayWithNoDaySaidIsTomorrows(t *testing.T) {
	now := at(2026, 11, 24, 20, 41)
	f := Fields{IsReminder: true, Text: "да платя тока", Date: "2026-11-24", Time: "09:00", TimeGiven: true, Repeat: "none"}
	d, problem := Build(f, "напомни ми в 9 сутринта да платя тока", now, berlin, 0)
	require.Empty(t, problem)
	assert.Equal(t, at(2026, 11, 25, 9, 0), d.Next)
	assert.Contains(t, d.Corrected, "next_day")
}

func TestADatePassedIsAProblem(t *testing.T) {
	now := at(2026, 11, 24, 20, 41)
	f := Fields{IsReminder: true, Text: "да платя тока", Date: "2026-11-24", Time: "09:00", TimeGiven: true, Repeat: "none"}
	_, problem := Build(f, "напомни ми днес в 9 да платя тока", now, berlin, 0)
	assert.Equal(t, Past, problem)
}

func TestABirthdayIsYearlyWithTheDayBefore(t *testing.T) {
	now := at(2026, 11, 24, 20, 41)
	// The model gave this year's date, which has passed.
	f := Fields{IsReminder: true, Text: "рожденият ден на мама", Date: "2026-03-12", Time: "09:00", Repeat: Yearly, DayBefore: true}
	d, problem := Build(f, "рожденият ден на мама е на 12 март, напомняй ми", now, berlin, 0)
	require.Empty(t, problem)
	assert.Equal(t, Rule{First: Day{2027, 3, 12}, Minute: 9 * 60, Repeat: Yearly, EarlyDays: 1}, d.Rule)
	assert.Equal(t, at(2027, 3, 11, 9, 0), d.Next)
	assert.True(t, d.Early)
}

// P118: how early the person wants to be reminded, read in the words by the code.
func TestTheCodeReadsHowEarly(t *testing.T) {
	for message, want := range map[string]int{
		"напомни ми една седмица предварително че имам час за фризьор":        7,
		"Една седмица предварително":                                          7,
		"напомни ми 3 дни по-рано":                                            3,
		"три дни преди това":                                                  3,
		"напомни ми и ден преди":                                              1,
		"две седмици преди срока":                                             14,
		"и предния ден":                                                       1,
		"рожденият ден на мама е на 12 март":                                  0,
		"рожденият ден преди всичко":                                          0,
		"напомни ми дни предварително":                                        0,
		"напомни ми след 3 дни да платя тока":                                 0,
		"напомни ми утре в 9 да платя тока":                                   0,
		"напомни ми 90 дни по-рано":                                           0,
		"напомни ми 5 дена предварително за прегледа":                         5,
		"Запиши и ми напомни една седмица предварително … на 10.03.2027 от 9": 7,
	} {
		assert.Equal(t, want, Read(message, at(2026, 12, 5, 16, 40), berlin).EarlyDays, message)
	}
}

// P118: "от 9:30 часът" is an hour; "от 18.01.2027" and "от 3 дни" are not.
func TestTheCodeReadsAnHourAfterOt(t *testing.T) {
	now := at(2026, 12, 5, 16, 40)
	for message, want := range map[string]int{
		"час за фризьор на 10.03.2027 от 9:30 часът":  9*60 + 30,
		"на 18.01.2027 от 9:00 имам час за ветеринар": 9 * 60,
		"от 10 часа":    10 * 60,
		"от 10:30 ч.":   10*60 + 30,
		"от 8.45 часа":  8*60 + 45,
		"от 6 вечерта":  -1,
		"от 18.01.2027": -1,
		"от 3 дни":      -1,
	} {
		r := Read(message, now, berlin)
		if want < 0 {
			assert.Nil(t, r.Minute, message)
			continue
		}
		require.NotNil(t, r.Minute, message)
		assert.Equal(t, want, *r.Minute, message)
	}
	r := Read("от 9:30 часът, в 8 сутринта", now, berlin)
	require.NotNil(t, r.Minute)
	assert.Equal(t, 8*60, *r.Minute, "the hour after „в“ wins")
}

// P118, 2026-12-05 16:40: "една седмица предварително … на 10.03.2027 от 9:30" was kept with no
// early sending; now it comes a week before and on the day.
func TestAnAppointmentWithAWeekBefore(t *testing.T) {
	now := at(2026, 12, 5, 16, 40)
	f := Fields{IsReminder: true, Text: "запазен час за фризьор", Date: "2027-03-10", Time: "09:30", TimeGiven: true, Repeat: "none"}
	d, problem := Build(f, "Запиши и ми напомни една седмица предварително че имам запазен час за фризьор на 10.03.2027 от 9:30 часът", now, berlin, 0)
	require.Empty(t, problem)
	assert.Equal(t, Rule{First: Day{2027, 3, 10}, Minute: 9*60 + 30, Repeat: Once, EarlyDays: 7}, d.Rule)
	assert.Equal(t, at(2027, 3, 3, 9, 30), d.Next)
	assert.True(t, d.Early)
	assert.Contains(t, ProposalText(d, now, berlin, false), "сряда, 10.03.2027, в 09:30; и седмица по-рано — сряда, 03.03.2027, в 09:30")

	// A correction that does not speak of it keeps it; one that does changes it.
	f.Time = "10:00"
	d, problem = Build(f, "не, в 10", now, berlin, 7)
	require.Empty(t, problem)
	assert.Equal(t, 7, d.Rule.EarlyDays)
	d, _ = Build(f, "не, 3 дни по-рано", now, berlin, 7)
	assert.Equal(t, 3, d.Rule.EarlyDays)

	// No early sending for what comes every day, nor for "след 20 минути".
	d, _ = Build(Fields{IsReminder: true, Text: "хапчето", Date: "2026-12-06", Time: "08:00", TimeGiven: true, Repeat: Daily}, "всеки ден в 8 и ден преди", now, berlin, 0)
	assert.Equal(t, 0, d.Rule.EarlyDays)
	d, _ = Build(Fields{IsReminder: true, Text: "фурната", MinutesFromNow: 20, Repeat: "none"}, "след 20 минути", now, berlin, 2)
	assert.Equal(t, 0, d.Rule.EarlyDays)
}

// P124: an early sending as far ahead as the repeat would take the place of the day itself; the
// code drops it and the proposal says why, so the "да" is not for something that will not come.
func TestAnEarlySendingTheRepeatCannotHaveIsDropped(t *testing.T) {
	now := at(2026, 12, 7, 10, 0)
	weekly := Fields{IsReminder: true, Text: "изнеси боклука", Date: "2026-12-08", Time: "19:00", TimeGiven: true, Repeat: Weekly}
	d, problem := Build(weekly, "напомняй ми всеки вторник в 19 да изнеса боклука, една седмица предварително", now, berlin, 0)
	require.Empty(t, problem)
	assert.Equal(t, 0, d.Rule.EarlyDays)
	assert.Equal(t, 7, d.DroppedEarly)
	assert.Contains(t, d.Corrected, "early")
	assert.Contains(t, ProposalText(d, now, berlin, false),
		"(без известие седмица по-рано: напомнянето идва всяка седмица и то би паднало върху самото напомняне)")

	monthly := Fields{IsReminder: true, Text: "наема", Date: "2026-12-31", Time: "09:00", TimeGiven: true, Repeat: Monthly}
	d, problem = Build(monthly, "всеки месец на 31-во в 9 за наема, 4 седмици предварително", now, berlin, 0)
	require.Empty(t, problem)
	assert.Equal(t, 0, d.Rule.EarlyDays)
	assert.Equal(t, 28, d.DroppedEarly)
	assert.Contains(t, ProposalText(d, now, berlin, false), "без известие 28 дни по-рано: напомнянето идва всеки месец")

	// Less than the repeat stays, and says nothing of a drop.
	d, _ = Build(monthly, "всеки месец на 31-во в 9 за наема, 3 дни предварително", now, berlin, 0)
	assert.Equal(t, 3, d.Rule.EarlyDays)
	assert.Zero(t, d.DroppedEarly)
	assert.NotContains(t, ProposalText(d, now, berlin, false), "без известие")
	d, _ = Build(weekly, "всеки вторник в 19, 3 дни предварително", now, berlin, 0)
	assert.Equal(t, 3, d.Rule.EarlyDays)
	d, _ = Build(weekly, "всеки вторник в 19, 6 дни предварително", now, berlin, 0)
	assert.Equal(t, 6, d.Rule.EarlyDays, "the most a weekly one allows")

	// The early sending of a yearly one, kept from it, is dropped quietly when it becomes weekly:
	// the person did not say it in this message.
	d, _ = Build(weekly, "не, всеки вторник", now, berlin, 7)
	assert.Equal(t, 0, d.Rule.EarlyDays)
	assert.Zero(t, d.DroppedEarly)
	assert.Contains(t, d.Corrected, "early")
}

// P118, 2026-12-05 16:43: "на 18.01.2027 от 9:00 имам час за ветеринар" was proposed as every year,
// the day before and on the day. A date with its year and no word of every year is one day.
func TestADateWithItsYearIsNotYearly(t *testing.T) {
	now := at(2026, 12, 5, 16, 43)
	f := Fields{IsReminder: true, Text: "час за ветеринар", Date: "2027-01-18", Time: "09:00", TimeGiven: true, Repeat: Yearly, DayBefore: true}
	d, problem := Build(f, "Напомни ми че на 18.01.2027 от 9:00 имам час за ветеринар", now, berlin, 0)
	require.Empty(t, problem)
	assert.Equal(t, Rule{First: Day{2027, 1, 18}, Minute: 9 * 60, Repeat: Once}, d.Rule)
	assert.Contains(t, d.Corrected, "once")

	// With a word of every year, or with no year, the yearly stays.
	f = Fields{IsReminder: true, Text: "рожденият ден на мама", Date: "2027-03-12", Time: "09:00", Repeat: Yearly, DayBefore: true}
	d, _ = Build(f, "рожденият ден на мама е на 12.03.2027", now, berlin, 0)
	assert.Equal(t, Rule{First: Day{2027, 3, 12}, Minute: 9 * 60, Repeat: Yearly, EarlyDays: 1}, d.Rule)
	f = Fields{IsReminder: true, Text: "вноската", Date: "2027-01-18", Time: "09:00", Repeat: Yearly}
	d, _ = Build(f, "напомняй ми всяка година на 18.01.2027 за вноската", now, berlin, 0)
	assert.Equal(t, Yearly, d.Rule.Repeat)
	d, _ = Build(f, "напомни ми на 11.01 за вноската", now, berlin, 0)
	assert.Equal(t, Yearly, d.Rule.Repeat, "no year written: the model's reading stays")
}

func TestNotAReminderAndNoText(t *testing.T) {
	now := at(2026, 11, 24, 20, 41)
	_, problem := Build(Fields{IsReminder: false}, "напомни ми какво говорихме вчера", now, berlin, 0)
	assert.Equal(t, NotReminder, problem)
	_, problem = Build(Fields{IsReminder: true, Text: "  "}, "напомни ми утре", now, berlin, 0)
	assert.Equal(t, NoText, problem)
}

func TestTheProposalSaysTheYear(t *testing.T) {
	now := at(2026, 11, 24, 20, 41)
	f := Fields{IsReminder: true, Text: "да платя тока", Date: "2026-11-25", Time: "09:00", TimeGiven: true, Repeat: "none"}
	d, _ := Build(f, "напомни ми утре в 9 да платя тока", now, berlin, 0)
	text := ProposalText(d, now, berlin, true)
	assert.Contains(t, text, "Ще ти напомня: „да платя тока“")
	assert.Contains(t, text, "утре, сряда, 25.11.2026, в 09:00")
	assert.Contains(t, text, "в Telegram и тук")
}

// P179: "след два часа" was left to the model, "след час и половина" was read as one hour, and "след 3 дни
// в 9" as this hour of that day.
func TestATimeFromNowInWords(t *testing.T) {
	now := at(2026, 11, 24, 20, 41)
	for message, want := range map[string]time.Duration{
		"след два часа ми кажи да извадя месото": 2 * time.Hour,
		"след час и половина":                    90 * time.Minute,
		"след 2 часа и половина":                 150 * time.Minute,
		"след десет минути":                      10 * time.Minute,
		"след двайсет мин.":                      20 * time.Minute,
		"след половин час":                       30 * time.Minute,
		"след две седмици":                       14 * 24 * time.Hour,
		"след 3 дни":                             3 * 24 * time.Hour,
		"след двама души":                        0,
	} {
		assert.Equal(t, want, Read(message, now, berlin).FromNow, message)
	}
	for _, message := range []string{"след 3 дни в 9 да платя тока", "след три дни в 9 да платя тока"} {
		r := Read(message, now, berlin)
		require.NotNil(t, r.Day, message)
		assert.Equal(t, Day{2026, 11, 27}, *r.Day, message)
		require.NotNil(t, r.Minute, message)
		assert.Equal(t, 9*60, *r.Minute, message)
		assert.Zero(t, r.FromNow, message)
		assert.True(t, r.DateSaid, message)
	}
}
