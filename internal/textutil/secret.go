package textutil

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Secrets never go into the memories (P123): a memory is put into the prompt of later turns, into
// the answers and into the backups, and a fact about the person does not need its value. Until
// 2026-12-11 only a line of the prompt said so; the code now refuses a memory that holds one, on
// every path that writes one. Nothing of the kind was in the memories when this was written (only
// the count was looked at, never a value).
//
// What counts, so that no ordinary fact is refused (0 of the real messages and memories match):
//   - an IBAN whose check digits are right (mod 97);
//   - a card number: 13 to 19 digits, in groups or not, whose Luhn sum is right;
//   - a password, a PIN or a CVV with its value: "парола: …", "PIN=…", or "паролата ми е …" when
//     the value has a digit or a sign ("паролата е сменена" is a fact, not a secret).

// Kinds of secret LooksSecret reports.
const (
	SecretIBAN     = "iban"
	SecretCard     = "card"
	SecretPassword = "password"
)

var (
	ibanCandidate = regexp.MustCompile(`(?i)\b[A-Z]{2}\d{2}(?:[ ]?[A-Z0-9]){11,30}\b`)
	cardCandidate = regexp.MustCompile(`(?:^|[^\d])(\d(?:[ -]?\d){12,18})(?:[^\d]|$)`)
	// labelWords names the words that announce a secret (the regexp, no credential: gosec G101
	// reads a variable named after one as a hard-coded password).
	labelWords = `(?:парол\p{L}*|password|passwd|пин(?:-?код\p{L}*)?|pin(?:-?code)?|пин-?ът|cvv|cvc)`
	// "парола: x", "PIN = 1234"
	secretWithSign = regexp.MustCompile(`(?i)(?:^|[^\p{L}])` + labelWords + `(?:\s+\p{L}+){0,3}\s*[:=]\s*\S+`)
	// "паролата ми за пощата е Kotka12!", "my password is x9"
	secretWithVerb = regexp.MustCompile(`(?i)(?:^|[^\p{L}])` + labelWords + `(?:\s+\p{L}+){0,4}?\s+(?:е|is)\s+(\S+)`)
)

// LooksSecret reports whether a text holds a secret, and of which kind. The value is never returned:
// callers log the kind only.
func LooksSecret(text string) (kind string, ok bool) {
	for _, m := range ibanCandidate.FindAllString(text, -1) {
		if ibanIn(m) {
			return SecretIBAN, true
		}
	}
	for _, m := range cardCandidate.FindAllStringSubmatch(text, -1) {
		digits := strings.NewReplacer(" ", "", "-", "").Replace(m[1])
		if len(digits) >= 13 && len(digits) <= 19 && luhn(digits) && !oneDigit(digits) {
			return SecretCard, true
		}
	}
	if secretWithSign.MatchString(text) {
		return SecretPassword, true
	}
	for _, m := range secretWithVerb.FindAllStringSubmatch(text, -1) {
		if valueLike(strings.TrimRight(m[1], ".,;!?\"„“'")) {
			return SecretPassword, true
		}
	}
	return "", false
}

// ibanIn tells whether a candidate, or its start up to a space, is an IBAN: the candidate takes the
// words after it too ("BG80BNBG96611020345678 BIC BNBGBGSF", "… 3456 78 EUR"), and whole it failed
// the check, so the IBAN went into a memory (review 2026-12-19, #15).
func ibanIn(candidate string) bool {
	groups := strings.Fields(candidate)
	for n := len(groups); n >= 1; n-- {
		if validIBAN(strings.Join(groups[:n], "")) {
			return true
		}
	}
	return false
}

// validIBAN checks the length and the check digits of an IBAN (ISO 13616: the first four moved to
// the end, letters as 10-35, the number mod 97 is 1).
func validIBAN(s string) bool {
	s = strings.ToUpper(s)
	if len(s) < 15 || len(s) > 34 {
		return false
	}
	var b strings.Builder
	for _, r := range s[4:] + s[:4] {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteString(strconv.Itoa(int(r-'A') + 10))
		default:
			return false
		}
	}
	n, ok := new(big.Int).SetString(b.String(), 10)
	return ok && new(big.Int).Mod(n, big.NewInt(97)).Int64() == 1
}

// luhn checks the Luhn sum of a card number.
func luhn(digits string) bool {
	sum := 0
	double := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

// oneDigit: "0000000000000" passes Luhn and is no card.
func oneDigit(digits string) bool {
	return strings.Count(digits, digits[:1]) == len(digits)
}

// valueLike tells whether a word after "паролата е" is a value: it has a digit or a sign, or mixes
// upper and lower case letters ("сменена" and "дълга" are not values).
func valueLike(w string) bool {
	if w == "" {
		return false
	}
	var upper, lower bool
	for _, r := range w {
		switch {
		case unicode.IsDigit(r), unicode.IsPunct(r), unicode.IsSymbol(r):
			return true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsLower(r):
			lower = true
		}
	}
	return upper && lower
}
