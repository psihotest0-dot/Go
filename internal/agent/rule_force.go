package agent

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"go-monolith/internal/agent/asks"
)

// "Отсега нататък пиши числата с цифри", "Запиши си правило: …" is a request for a rule, and the first
// round must propose one (P176, 2026-12-22). Left to the model it was proposed 2 times of 15 in the
// review of the tools (go-monolith-backups\measurements\p176_tools_2026-12-22): she answered "Разбира се,
// оттук нататък ще ги пиша с цифри", and in the next conversation knew nothing of it. With the button "Как
// да говорим", which requires the same two tools, 3 of 3.
//
// Only the rule is on offer, not the note on how to talk: a rule stands first in the prompt of every
// conversation, and "отсега нататък" asks for no less (the model chose the note 2 times of 4).
//
// Nothing is saved by these words: the tool makes a proposal, and his "да" keeps it
// (codeanswers/proposal_yes.go).

const ruleTool = "save_global_rule"

// maxRuleAskRunes: a longer message is a story that has such a word in it.
const maxRuleAskRunes = 300

var (
	// ruleNamed: a rule asked for by its name.
	ruleNamed = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:запиши|запомни|запази|добави|сложи|създай|направи|въведи)\s+(?:си\s+)?(?:го\s+|това\s+)?(?:като\s+)?(?:(?:ново|общо|глобално|едно|още\s+едно|следното|такова)\s+)?правило|(?:искам|нека)\s+(?:да\s+)?(?:имаш|имаме|запишеш|въведем|въведеш|е)\s+(?:(?:ново|едно|общо)\s+)?правило|ново\s+правило\s*[:–-]|(?:add|save|make|set)\s+(?:this\s+as\s+)?(?:a|an|the|new)?\s*(?:new\s+|global\s+)?rule)(?:\P{L}|$)`)
	// ruleFromNow: a wish for all the answers to come.
	ruleFromNow = regexp.MustCompile(`(?i)(?:^|\P{L})(?:от\s*сега\s+(?:нататък|насетне|напред)|оттук\s+(?:нататък|насетне)|от\s+(?:днес|утре)\s+нататък|занапред|за\s+в\s+бъдеще|в\s+бъдеще|from\s+now\s+on|in\s+(?:the\s+)?future|going\s+forward)(?:\P{L}|$)`)
	// ruleAlways: "винаги" and "никога" ask for one only with a verb that tells her to do something:
	// "никога не съм ходил там" is about him, "ти винаги ме разбираш" about her.
	ruleAlways = regexp.MustCompile(`(?i)(?:^|\P{L})(?:винаги|никога|всеки\s+път|always|never|every\s+time)(?:\P{L}|$)`)
	// tellsHer: what she can do in an answer, told to her: an imperative ("пиши", "не започвай").
	tellsHer = regexp.MustCompile(`(?i)(?:^|\P{L})(?:` + answerImperatives + `)(?:\P{L}|$)`)
	// wantsHer: the same as a wish, "искам да ми пишеш", "нека отговаряш", "можеш ли да пишеш".
	wantsHer = regexp.MustCompile(`(?i)(?:^|\P{L})(?:да|нека)\s+(?:не\s+)?(?:(?:ми|ме|си|се|го|ги|я)\s+){0,2}(?:` + answerVerbs + `)(?:\P{L}|$)`)
	// englishHer: English has one form for both, so it must follow the words of the rule or begin the
	// sentence ("from now on always write", "never use emojis").
	englishHer = regexp.MustCompile(`(?i)(?:^|[.!,:]\s*|(?:from\s+now\s+on|in\s+(?:the\s+)?future|going\s+forward|always|never|every\s+time|please|don['’]?t|do\s+not)[\s,]+)(?:please\s+|always\s+|never\s+|don['’]?t\s+|do\s+not\s+)*(?:write|answer|reply|respond|use|speak|talk|call|say|tell|ask|give|keep|start|end|begin|finish|explain|show|quote|mention|translate|be)(?:\P{L}|$)`)
	// ruleNot: words of a rule that is not hers to keep: a reminder, a file, a removal of a rule.
	ruleNot = regexp.MustCompile(`(?i)(?:напомн|remind|\bi\s+(?:always|never)\b|файл|папк|бележник|(?:махни|изтрий|премахни|спри|забрави)\s+(?:\P{L}*\p{L}+\s+){0,2}?правил|(?:remove|delete)\s+(?:the\s+)?rule)`)
)

const (
	answerImperatives = `пиши|напиши|отговаряй|казвай|говори|питай|задавай|давай|ползвай|използвай|употребявай|започвай|завършвай|приключвай|обяснявай|превеждай|споменавай|слагай|показвай|цитирай|посочвай|изброявай|наричай|обръщай|бъди|прави|пропускай|избягвай|добавяй|закръгляй|разказвай|съветвай|хвали|шегувай|повтаряй|извинявай|дръж|поздравявай|ограничавай|съкращавай`
	answerVerbs       = `пишеш|отговаряш|казваш|говориш|питаш|задаваш|даваш|ползваш|използваш|употребяваш|започваш|завършваш|приключваш|обясняваш|превеждаш|споменаваш|слагаш|показваш|цитираш|посочваш|изброяваш|наричаш|обръщаш|бъдеш|си|правиш|пропускаш|избягваш|добавяш|закръгляш|разказваш|съветваш|хвалиш|шегуваш|повтаряш|извиняваш|държиш|поздравяваш|ограничаваш|съкращаваш`
)

// asksForRule tells whether a message asks for a rule of her answers.
func asksForRule(message string) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	if message == "" || utf8.RuneCountInString(message) > maxRuleAskRunes || len(linksOf(message)) > 0 ||
		ruleNot.MatchString(message) || asks.ForManySteps(message) {
		return false
	}
	if ruleNamed.MatchString(message) {
		return true
	}
	now, always := ruleFromNow.MatchString(message), ruleAlways.MatchString(message)
	if !now && !always {
		return false
	}
	return tellsHer.MatchString(message) || wantsHer.MatchString(message) || englishHer.MatchString(message)
}
