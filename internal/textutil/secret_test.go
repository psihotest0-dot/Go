package textutil

import "testing"

// The samples are public example numbers (the IBAN of the ISO standard and of the Bulgarian
// National Bank's examples, the test cards of the card networks), never real ones.
func TestLooksSecretFindsTheValues(t *testing.T) {
	cases := []struct {
		text string
		kind string
	}{
		{"IBAN-ът ми е GB82 WEST 1234 5698 7654 32", SecretIBAN},
		{"сметката е BG80BNBG96611020345678", SecretIBAN},
		{"Сметка: bg80 bnbg 9661 1020 3456 78.", SecretIBAN},
		// Words after it, as bank details are written (review 2026-12-19, #15).
		{"запомни: IBAN BG80BNBG96611020345678 BIC BNBGBGSF", SecretIBAN},
		{"сметка BG80 BNBG 9661 1020 3456 78 EUR", SecretIBAN},
		{"картата ми е 4111 1111 1111 1111", SecretCard},
		{"card 5500-0000-0000-0004 expires soon", SecretCard},
		{"номер 4012888888881881", SecretCard},
		{"паролата за пощата: Kotka12", SecretPassword},
		{"Парола = нещо", SecretPassword},
		{"PIN: 4821", SecretPassword},
		{"ПИН-кодът на картата: 0000", SecretPassword},
		{"паролата ми за пощата е Kotka12!", SecretPassword},
		{"my password is hunter2", SecretPassword},
		{"пинът е 4821.", SecretPassword},
		{"CVV: 123", SecretPassword},
	}
	for _, c := range cases {
		kind, ok := LooksSecret(c.text)
		if !ok || kind != c.kind {
			t.Errorf("LooksSecret(%q) = %q, %v; want %q", c.text, kind, ok, c.kind)
		}
	}
}

func TestLooksSecretLeavesOrdinaryFacts(t *testing.T) {
	for _, text := range []string{
		"Потребителят смени паролата си за пощата.",
		"паролата е сменена",
		"паролата ми е дълга, но я помня",
		"Иска пароли да не се пазят в спомените.",
		"Телефонът му е 0888 123 456.",
		"Роден е на 12.03.1985 г.",
		"Сметката за ток е 84,20 лв. до 25-ти.",
		"Плаща 1500 лв. наем на месец.",
		"Номерът на поръчката е 1234567890123.", // 13 digits, wrong Luhn sum
		"0000000000000",
		"ISBN 978-3-16-148410-0",
		"Обича пингвини: виждал ги е в зоопарка.",
		"Спринт: 5 км за 25 минути.",
		"Writes Go code with the pin package.",
		"Prefers spinning: twice a week.",
		"AB12 is the flat number",
	} {
		if kind, ok := LooksSecret(text); ok {
			t.Errorf("LooksSecret(%q) = %q; want no secret", text, kind)
		}
	}
}

func TestValidIBANAndLuhn(t *testing.T) {
	if !validIBAN("GB82WEST12345698765432") || validIBAN("GB83WEST12345698765432") {
		t.Fatal("validIBAN does not check the digits")
	}
	if !luhn("4111111111111111") || luhn("4111111111111112") {
		t.Fatal("luhn does not check the sum")
	}
}
