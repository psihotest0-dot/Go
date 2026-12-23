package agent

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/reminders"
)

func TestTheDaysOfAPointAreWorkedOut(t *testing.T) {
	monday := reminders.Day{Year: 2026, Month: time.December, Day: 14}
	for point, want := range map[string]string{
		"Тази седмица има само 4 работни дни, тъй като в петък е почивен ден.": "През седмицата 14.12–20.12.2026 има само 4 работни дни, тъй като в петък, 18.12.2026, е почивен ден.",
		"Планира да напазарува в четвъртък сутринта преди работа.":             "Планира да напазарува в четвъртък, 17.12.2026, сутринта преди работа.",
		"Утре в 15:00 ще закара колата на сервиз.":                             "На 15.12.2026, вторник, в 15:00 ще закара колата на сервиз.",
		"Уморен е, защото снощи е спал само 4 часа.":                           "Уморен е, защото вечерта на 13.12.2026, неделя, е спал само 4 часа.",
		"След два дни пристига брат му и ще остане една седмица.":              "На 16.12.2026, сряда, пристига брат му и ще остане една седмица.",
		"Има час за лекар за утре.":                                            "Има час за лекар за 15.12.2026, вторник.",
		"Ще се видят в понеделник.":                                            "Ще се видят в понеделник, 21.12.2026.",
		"Притеснява се за изпита по немски на 20 декември.":                    "Притеснява се за изпита по немски на 20.12.2026.",
		"Ще пътува на 5 януари и ще се върне на 12.01.":                        "Ще пътува на 05.01.2027 и ще се върне на 12.01.2027.",
		"Ще ходи на 15 май 2028 и на 31 февруари.":                             "Ще ходи на 15 май 2028 и на 31 февруари.",
		"Ще плати до 10.50 евро за 2.13 кг.":                                   "Ще плати до 10.50 евро за 2.13 кг.",
		"Роден е на 3 май.":                                                    "Роден е на 3 май.",
		"Довечера ще гледа филм, а вчера е тичал 5 км.":                        "Вечерта на 14.12.2026, понеделник, ще гледа филм, а на 13.12.2026, неделя, е тичал 5 км.",
		"Преди 3 седмици е сменил работата си.":                                "На 23.11.2026, понеделник, е сменил работата си.",
		"Следващия месец започва курс.":                                        "През януари 2027 започва курс.",
		"Миналата седмица е бил болен":                                         "През седмицата 07.12–13.12.2026 е бил болен",
		"До днес не е платил; от вчера чака отговор.":                          "До 14.12.2026, понеделник, не е платил; от 13.12.2026, неделя, чака отговор.",
		"След седмица ще има изпит, след 10 дни отпуск.":                       "На 21.12.2026, понеделник, ще има изпит, на 24.12.2026, четвъртък, отпуск.",

		"В четвъртък е бил на пазар.":                   "В четвъртък е бил на пазар.",
		"Ще тренира всеки петък.":                       "Ще тренира всеки петък.",
		"Ще плати тока във вторник, 22.12.2026.":        "Ще плати тока във вторник, 22.12.2026.",
		"Обича неделните обеди и предутрешната тишина.": "Обича неделните обеди и предутрешната тишина.",
		"Котката му се казва Шаро и е на 3 години.":     "Котката му се казва Шаро и е на 3 години.",
		"Спи по 4 часа и след час ще легне.":            "Спи по 4 часа и след час ще легне.",
		"Преди три години се е преместил в друг град.":  "Преди три години се е преместил в друг град.",
	} {
		assert.Equal(t, want, daysWorkedOut(point, monday))
	}
	// The end of the year, from a Sunday.
	assert.Equal(t, "На 01.01.2028, събота, почива; през седмицата 27.12–02.01.2028 е свободен.",
		daysWorkedOut("Утре почива; тази седмица е свободен.", reminders.Day{Year: 2027, Month: time.December, Day: 31}))
}

// addMessageAt stores one message of the person written at at.
func (e *summaryEnv) addMessageAt(t *testing.T, session, content string, at time.Time) {
	t.Helper()
	_, err := e.db.SqlDB.ExecContext(e.ctx, `INSERT INTO messages (user_id, session_id, role, content, created_at) VALUES ($1, $2, 'user', $3, $4)`,
		e.userID, session, content, at)
	require.NoError(t, err)
}

func (e *summaryEnv) summaryAsStored(t *testing.T, session string) string {
	t.Helper()
	row, err := e.db.Queries.GetSessionSummary(e.ctx, db.GetSessionSummaryParams{UserID: e.userID, SessionID: session})
	require.NoError(t, err)
	return row.Summary
}

// Messages of two days are read in two passes, each with its day at its points - also when midnight in
// Germany is not midnight in UTC. The model's own mark does not stand.
func TestThePointsOfASummaryHaveTheDayOfTheirMessages(t *testing.T) {
	e := newSummaryEnv(t)
	loc := reminders.Location()
	e.addMessageAt(t, "sess", "първи", time.Date(2026, 12, 14, 21, 0, 0, 0, loc))
	e.addMessageAt(t, "sess", "втори", time.Date(2026, 12, 14, 23, 50, 0, 0, loc))
	e.addMessageAt(t, "sess", "трети", time.Date(2026, 12, 15, 0, 10, 0, 0, loc))
	e.model.setFailure(nil, "- Утре ще ходи на сервиз.\n- (казано на 01.01.2020, сряда) Спи малко.")

	e.summarise("sess", time.Date(2026, 12, 16, 9, 0, 0, 0, loc))

	require.Equal(t, 2, e.model.calls(), "a pass for each day, in one run")
	assert.Contains(t, e.model.prompt(0), "първи")
	assert.Contains(t, e.model.prompt(0), "втори")
	assert.NotContains(t, e.model.prompt(0), "трети")
	assert.Contains(t, e.model.prompt(1), "(казано на 14.12.2026, понеделник)", "the second pass sees the points of the first")
	assert.Equal(t, "- (казано на 14.12.2026, понеделник) На 15.12.2026, вторник, ще ходи на сервиз.\n"+
		"- (казано на 14.12.2026, понеделник) Спи малко.\n"+
		"- (казано на 15.12.2026, вторник) На 16.12.2026, сряда, ще ходи на сервиз.\n"+
		"- (казано на 15.12.2026, вторник) Спи малко.", e.summaryAsStored(t, "sess"))
}

// The points of before the days get the day until which they were said, once.
func TestTheOldPointsOfASummaryGetTheDayItReached(t *testing.T) {
	e := newSummaryEnv(t)
	loc := reminders.Location()
	e.addMessageAt(t, "sess", "старо", time.Date(2026, 12, 10, 12, 0, 0, 0, loc))
	var id uuid.UUID
	require.NoError(t, e.db.SqlDB.QueryRowContext(e.ctx, `SELECT id FROM messages WHERE user_id = $1`, e.userID).Scan(&id))
	require.NoError(t, e.db.Queries.UpsertSessionSummary(e.ctx, db.UpsertSessionSummaryParams{UserID: e.userID, SessionID: "sess",
		Summary: "- Обича чай.\nБез тире", CoveredUntilMessageID: id, CoveredUntilAt: time.Date(2026, 12, 10, 12, 0, 0, 0, loc)}))
	for _, day := range []int{14, 15} {
		e.addMessageAt(t, "sess", "ново", time.Date(2026, 12, day, 12, 0, 0, 0, loc))
		e.summarise("sess", time.Date(2026, 12, day, 13, 0, 0, 0, loc))
	}
	assert.Equal(t, "- (казано до 10.12.2026) Обича чай.\n(казано до 10.12.2026) Без тире\n"+
		"(казано на 14.12.2026, понеделник) резюме-текст\n(казано на 15.12.2026, вторник) резюме-текст", e.summaryAsStored(t, "sess"))
}

// A point whose day the fold lost gets the latest day of the folded ones.
func TestAFoldedPointHasADay(t *testing.T) {
	last, ok := lastSaid([]string{"- (казано до 10.12.2026) а", "б", "- (казано на 14.12.2026, понеделник) в", "(казано на 30.11.2026, понеделник) г"})
	assert.True(t, ok)
	assert.Equal(t, reminders.Day{Year: 2026, Month: time.December, Day: 14}, last)
	_, ok = lastSaid([]string{"- а"})
	assert.False(t, ok)

	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 40)
	e.storeSummary(t, "sess", withSaidDay(fullSummary(), reminders.Day{Year: 2026, Month: time.December, Day: 1}), 29)
	e.model.setRespond(foldOr("- (казано на 01.12.2026, вторник) със ден\n- без ден", openai.FinishReasonStop))
	e.summarise("sess", e.at(40))
	stored := e.summaryAsStored(t, "sess")
	assert.True(t, strings.HasPrefix(stored, "- (казано на 01.12.2026, вторник) със ден\n- (казано до 01.12.2026) без ден\n"), stored)
}

// A day that is over stands in the prompt with how long ago it was and without its weekday; today and
// what is ahead stay as they are.
func TestTheDaysThatAreOverSayHowLongAgo(t *testing.T) {
	summary := "- (казано на 14.12.2026, понеделник) На 15.12.2026, вторник, в 15:00 ще закара колата; в четвъртък, 17.12.2026, пазар.\n" +
		"(казано до 10.12.2026) През седмицата 14.12–20.12.2026 има 4 работни дни.\nРоден е на 03.05.1990, четвъртък."
	assert.Equal(t, "- (казано на 14.12.2026, преди 3 дни) На 15.12.2026 (преди 2 дни), в 15:00 щеше да закара колата; в четвъртък, 17.12.2026, пазар.\n"+
		"(казано до 10.12.2026, преди 7 дни) През седмицата 14.12–20.12.2026 има 4 работни дни.\nРоден е на 03.05.1990, четвъртък.",
		overDays(summary, reminders.Day{Year: 2026, Month: time.December, Day: 17}))
	after := overDays(summary+"\nВ петък, 18.12.2026, почива. Във вторник, 22.12.2026, също.", reminders.Day{Year: 2027, Month: time.January, Day: 12})
	assert.Contains(t, after, "На 15.12.2026 (преди 28 дни), в 15:00 щеше да закара колата; на 17.12.2026 (преди 26 дни), пазар")
	assert.NotContains(t, after, "работни дни", "a week that is long over")
	week := "(казано на 14.12.2026, понеделник) През седмицата 14.12–20.12.2026 има 4 работни дни.\n(казано на 21.12.2026, понеделник) През седмицата 14.12–20.12.2026 е бил болен."
	assert.Equal(t, "(казано на 14.12.2026, преди 13 дни) През седмицата 14.12–20.12.2026 (преди 7 дни) имаше 4 работни дни.\n"+
		"(казано на 21.12.2026, преди 6 дни) През седмицата 14.12–20.12.2026 (преди 7 дни) е бил болен.", overDays(week, reminders.Day{Year: 2026, Month: time.December, Day: 27}))
	assert.Equal(t, "(казано на 21.12.2026, преди 7 дни) През седмицата 14.12–20.12.2026 (преди 8 дни) е бил болен.",
		overDays(week, reminders.Day{Year: 2026, Month: time.December, Day: 28}), "what was done stays")
	assert.Contains(t, after, "\nНа 18.12.2026 (преди 25 дни), почиваше. На 22.12.2026 (преди 21 дни), също.")
	assert.Contains(t, overDays(summary, reminders.Day{Year: 2026, Month: time.December, Day: 15}), "(казано на 14.12.2026, вчера)")
	assert.Equal(t, "", overDays("", reminders.Day{Year: 2027, Month: time.January, Day: 12}))
}

func TestAPointThatIsOverIsInThePastTense(t *testing.T) {
	for point, want := range map[string]string{
		"Планира да си купи колело и ще го кара.":                    "Планираше да си купи колело и щеше да го кара.",
		"Ще си почива вкъщи.":                                        "Щеше да си почива вкъщи.",
		"Ще се види с Петър и ще има час при лекар.":                 "Щеше да се види с Петър и щеше да има час при лекар.",
		"Има само 4 работни дни, защото в петък е почивен ден.":      "Имаше само 4 работни дни, защото в петък беше почивен ден.",
		"Има две котки и трябва да ги води на лекар.":                "Има две котки и трябваше да ги води на лекар.",
		"Сестра му е учителка и пристига за една седмица.":           "Сестра му е учителка и трябваше да пристигне за една седмица.",
		"Чувства се уморен и е много изморен, защото е спал 4 часа.": "Чувстваше се уморен и беше много изморен, защото е спал 4 часа.",
		"Няма да ходи на работа, няма куче.":                         "Нямаше да ходи на работа, няма куче.",
		"Иска да иска по-малко.":                                     "Искаше да иска по-малко.",
		"От 01.12.2026 (преди 40 дни) ще работи другаде.":            "От 01.12.2026 (преди 40 дни) ще работи другаде.",
		"Купи колелото за 395 евро, доволен е.":                      "Купи колелото за 395 евро, доволен е.",
	} {
		assert.Equal(t, want, inPast(point))
	}
	today := reminders.Day{Year: 2026, Month: time.December, Day: 20}
	assert.Equal(t, "* (казано на 14.12.2026, преди 14 дни) Купи колелото за 395 евро; Ани ще му гостува за Коледа; на 15.12.2026 (преди 13 дни), трябваше да мери.",
		overDays("* (казано на 14.12.2026, понеделник) Купи колелото за 395 евро; Ани ще му гостува за Коледа; на 15.12.2026, вторник, трябва да мери; има само 4 работни дни през седмицата 14.12–20.12.2026.",
			today.AddDays(8)), "each part of a folded point is over on its own")
	assert.Equal(t, "- (казано на 14.12.2026, преди 6 дни) На 15.12.2026 (преди 5 дни), ще мери, а на 22.12.2026, вторник, ще купи.",
		overDays("- (казано на 14.12.2026, понеделник) На 15.12.2026, вторник, ще мери, а на 22.12.2026, вторник, ще купи.", today), "one of its days is ahead")
	assert.Equal(t, "- (казано на 14.12.2026, преди 6 дни) Ще учи немски.", overDays("- (казано на 14.12.2026, понеделник) Ще учи немски.", today), "no day of its own")
}
