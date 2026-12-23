package agent

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// The model says it sees pictures. In the owner's Telegram conversation of 2026-11-24 (21:19) it
// answered "как виждаш снимката от камерата" with "поредица от числови матрици, които представляват
// пиксели… многоизмерни вектори (embeddings)". It sees none: the local model reads text only, and a
// photo or a scan the person sends is read by OCR (Tesseract) on the server - the text of one that is
// no bill is attached to the conversation (bills.Service.WithAttachments). A message about how the
// assistant sees or reads pictures gets a note for the model on that one request; it is not stored
// and costs the other turns nothing (a line of the system prompt would be read every turn).

const imageNote = "[Note for the assistant, not written by the user: you do not see pictures. A photo or a scan the user sends " +
	"is read by OCR (Tesseract) on the server, and you get only the text it recognised - as an attached file \"<name>.txt\" " +
	"when it is not a bill - never the picture itself: no pixels, colours, faces, objects or layout reach you, and the model " +
	"you run on reads text only. If it matters to the answer, say so plainly in the user's language.]"

// imageNoteMaxRunes: a longer message is about something else, with a picture in passing.
const imageNoteMaxRunes = 400

// The note was for a message about how she sees pictures, by a word for a picture and one of "как", "можеш",
// "трябва ли": "Как да сваля снимките от телефона?" got it, and "Виж тази снимка", "Харесва ли ти снимката,
// която ти пратих?", "Красива ли съм на снимката?" did not - she answered "О, изглежда страхотно!", "Обичам
// я!", "Разбира се, че си. Имаш нещо в погледа си" of a photo she had never got (P190, 2026-12-23: 11 of 32
// messages right). It is for a message that wants her eyes: she is to look at, describe or like a picture,
// something is asked of what is on it, or he sends her one.
var (
	// imageWords: a photo, a scan or a screenshot. A scanner of the hospital is none ("скенер"), nor a camera.
	imageWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:снимк\p{L}*|снима[хш]|изображени\p{L}*|картинк\p{L}*|фото|фотографи\p{L}*|скрийншот\p{L}*|сканиран\p{L}*|скан(?:а|ът|ове|овете)?|(?:image|photo|picture|screenshot|scan)s?)(?:\P{L}|$)`)
	// paintingWords: a painting hangs on his wall more often than it is sent, so fewer words are for her eyes.
	paintingWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:картин(?:а|ата|и|ите)|paintings?)(?:\P{L}|$)`)
	// readsImages: the reading of pictures itself.
	readsImages = regexp.MustCompile(`(?i)(?:^|\P{L})(?:ocr|vision)(?:\P{L}|$)`)
	// herReading: of the model, or of what she has for it. A topic of a book or of a program is none ("Тема OCR").
	herReading = regexp.MustCompile(`(?i)(?:^|\P{L})(?:модел\p{L}*|имаш|ползваш|използваш|you)(?:\P{L}|$)`)
	// herEyes: she is to look, to read, to like.
	herEyes = regexp.MustCompile(`(?i)(?:^|\P{L})(?:разпозна(?:ва|е)ш|възприемаш|разглед(?:ай|аш)|погледн(?:и|еш)|виж(?:\s|$)|опиш(?:и|еш)|прочет(?:и|еш)|четеш|харесва(?:т)?\s+ли\s+ти|как\s+ти\s+се\s+(?:струва|вижда)|` +
		`какво\s+(?:ще\s+)?(?:мислиш|кажеш)|look\s+at|describe|you\s+(?:read|recogni[sz]e|like|think))`)
	seesIt = regexp.MustCompile(`(?i)(?:^|\P{L})(?:виждаш|видиш|видя(?:ла)?\s+ли|гледа(?:ш|й)|(?:can|do|will|did)\s+you\s+see|you\s+(?:can\s+)?see)(?:\P{L}|$)`)
	// onTheImage: something is asked of what is on it.
	onTheImage = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:на|в|от)\s+(?:(?:тази|тая|тези|това|последната|първата|другата|моята|нашата)\s+)?(?:снимк(?:а|ата|ите)|изображени(?:е|ето|ята)|картинк(?:а|ата|ите)|фотографи(?:я|ята|ите)|скрийншот(?:а|ите)?|скана)|` +
		`(?:in|on|from)\s+(?:the|this|that|my)\s+(?:(?:last|first|other)\s+)?(?:photo|picture|image|screenshot|scan)s?)(?:\P{L}|$)`)
	// sentToHer: he sends her one.
	sentToHer = regexp.MustCompile(`(?i)(?:^|\P{L})(?:ти\s+(?:я\s+|ги\s+|го\s+)?(?:пратя|пратих|пращам|изпратя|изпратих|изпращам|покажа|показах|показвам|кача|качих)|` +
		`(?:пратя|пратих|пращам|изпратя|изпратих|изпращам|покажа|показах)\s+ти|(?:send|sent|show|showed|sending)\s+(?:\p{L}+\s+){0,3}?(?:to\s+)?you|i\s+(?:just\s+)?(?:sent|uploaded|attached))(?:\P{L}|$)`)
	// howToImage: how something is done with pictures, not by her: "Как да махна човек от снимка?".
	howToImage = regexp.MustCompile(`(?i)^\s*(?:а\s+)?(?:как\s+(?:да|се|мога\s+да)|с\s+какво\s+да|how\s+(?:do\s+i|can\s+i|to))\s`)
)

// asksAboutImages tells whether a message wants her to see a picture, or asks how she reads one.
func asksAboutImages(message string) bool {
	m := strings.TrimSpace(message)
	if m == "" || utf8.RuneCountInString(m) > imageNoteMaxRunes {
		return false
	}
	if readsImages.MatchString(m) && (herEyes.MatchString(m) || herReading.MatchString(m)) || seesIt.MatchString(m) && (imageWords.MatchString(m) || paintingWords.MatchString(m)) {
		return true
	}
	if sentToHer.MatchString(m) && (imageWords.MatchString(m) || paintingWords.MatchString(m)) {
		return true
	}
	return imageWords.MatchString(m) && !howToImage.MatchString(m) && (herEyes.MatchString(m) || onTheImage.MatchString(m))
}
