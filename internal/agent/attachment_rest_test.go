package agent

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/attachments"
)

// The text of the real photo of 2026-12-24.
const noticeText = "ПРОФЕСИОНАЛНА\nКВАЛИФИКАЦИЯ НА\nВОДАЧИТЕ НА ППС\n\nПревоз на товари\nИзпитни въпроси и казуси\nTUV NORD"

func TestWhatSpeaksOfAnAttachedFile(t *testing.T) {
	files := []attachments.File{{Info: attachments.Info{Name: "снимка_2026-12-24_12-52-53.jpg"}, Content: noticeText}}
	for _, m := range []string{"Какво пишеше на снимката?", "Преведи ми документа", "Къде е тази квалификация", "Прати ми файла", "what was in the photo", "Кога изтича договорът?"} {
		assert.True(t, speaksOfAttached(m, files), m)
	}
	for _, m := range []string{"Прати ми мейл че това е проба", "Оп как сме", "Заваля сняг", "Сега съм на физическото си работно място като шофьор", "Кога ти ги пращах?",
		"📎 Качих сметка: снимка.jpg", ""} {
		assert.False(t, speaksOfAttached(m, files), m)
	}
}

// An older file is not seen by a turn of Telegram, unless he speaks of it or just did; in the app it stays.
func TestAnOlderFileRestsInTelegram(t *testing.T) {
	const name = "снимка.jpg"
	for what, c := range map[string]struct {
		said    string
		message string
		age     string
		app     bool
		there   bool
	}{
		"something else":               {message: "Ще сготвя супа", age: "3 days"},
		"still new":                    {message: "Ще сготвя супа", age: "1 day", there: true},
		"he speaks of it":              {message: "Какво пишеше на снимката?", age: "3 days", there: true},
		"he goes on with it":           {said: "Какво пишеше на снимката?", message: "А къде се ходи?", age: "3 days", there: true},
		"he goes on with another talk": {said: "Ядох супа", message: "А ти какво прави?", age: "3 days"},
		"in the app":                   {message: "Ще сготвя супа", age: "3 days", app: true, there: true},
	} {
		t.Run(what, func(t *testing.T) {
			e := newAttachmentEnv(t)
			model := answeringModel()
			model.Response = liftModel(t, map[string]any{"about": aboutOther}).Response
			o := orchestratorWith(t, e, model)
			e.attach(t, e.userID, "tg-1", name, noticeText)
			_, err := e.db.SqlDB.ExecContext(context.Background(), "UPDATE chat_attachments SET updated_at = now() - $2::interval WHERE user_id = $1", e.userID, c.age)
			require.NoError(t, err)
			if c.said != "" {
				_, err := o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: c.said})
				require.NoError(t, err)
				model.Requests, model.LastSchema = nil, nil
			}

			if c.app {
				askAboutFiles(t, o, e.userID, "tg-1")
			} else {
				_, err = o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: c.message})
				require.NoError(t, err)
			}

			if c.there {
				assert.Contains(t, systemPromptOf(t, model), name)
			} else {
				assert.NotContains(t, systemPromptOf(t, model), name)
				assert.Nil(t, model.LastSchema, "nobody is asked whether the message is about it")
			}
			list, err := e.svc.List(context.Background(), e.userID, "tg-1")
			require.NoError(t, err)
			assert.Len(t, list, 1, "nothing is deleted")
		})
	}
}
