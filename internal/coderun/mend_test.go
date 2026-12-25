package coderun

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const (
	bill = `import csv

# сметка
def razdeli(suma, hora):
    return round(suma / hora, 2)

def pokaji(x):
    print("Всеки плаща", x, "евро")

suma = float(input("Обща сметка: "))
hora = int(input("Колко души сте: "))
pokaji(razdeli(suma, hora))
`
	bank = `class Smetka:
    """Сметка
в банката."""
    def __init__(self, ime, pari=0):
        self.ime = ime
        self.pari = pari

    def iztegli(self, suma):
        if suma > self.pari:
            print("Няма достатъчно пари")
        self.pari -= suma

    @property
    def ima(self):
        return self.pari > 0

s = Smetka("Ана", 5)
s.iztegli(10)
print(s.pari)
`
)

func TestTheBlocksOfAnAnswerAreOneProgram(t *testing.T) {
	f, better, use := "def f(n):\n    return 1 / n\n", "def f(n):\n    return 1 / (n or 1)\n", "print(f(5))\n"
	for name, c := range map[string][2][]string{
		"one":                   {{f}, {f}},
		"an example of its use": {{f, use}, {f + use}},
		"moved to the right":    {{f, "  x = f(5)\n  print(x)\n"}, {f + "x = f(5)\nprint(x)\n"}},
		"then a better one":     {{f, use, better}, {better + use}},
		"the same once more":    {{f, f}, {f}},
		"then the whole":        {{f, use, better + "print(f(0))\n"}, {better + "print(f(0))\n"}},
		"a second function":     {{f, "def g(n):\n    return f(n)\n"}, {f + "def g(n):\n    return f(n)\n"}},
		"none":                  {nil, {""}},
	} {
		assert.Equal(t, bare(c[1][0]), bare(Together(c[0])), name)
	}
	assert.True(t, Uses(use, f))
	assert.False(t, Uses(f+use, better), "it has its own")
	assert.False(t, Uses("print(5)\n", f))
	assert.False(t, Uses("print(x)\n", "x = 5\n"), "a name that anything may have")
}

// What she writes when she corrects code, and the program that is run of it.
func TestTheCorrectedCodeIsMadeWhole(t *testing.T) {
	fixed := "def razdeli(suma, hora):\n    if hora == 0:\n        return 0\n    return round(suma / hora, 2)\n"
	withFixed := "import csv\n\n# сметка\n" + fixed + "def pokaji(x):\n    print(\"Всеки плаща\", x, \"евро\")\n\nsuma = float(input(\"Обща сметка: \"))\nhora = int(input(\"Колко души сте: \"))\npokaji(razdeli(suma, hora))\n"
	whole := "def razdeli(suma, hora):\n    return round(suma / hora, 2) if hora else 0\n\ndef pokaji(x):\n    print(\"Всеки плаща\", x, \"евро\")\n\ntry:\n    suma = float(input(\"Обща сметка: \"))\n    hora = int(input(\"Колко души сте: \"))\n    pokaji(razdeli(suma, hora))\nexcept ValueError:\n    print(\"Само числа\")\n"
	iztegli := "def iztegli(self, suma):\n    if suma > self.pari:\n        print(\"Няма достатъчно пари\")\n        return\n    self.pari -= suma\n"
	inBank := "class Smetka:\n    \"\"\"Сметка\n    в банката.\"\"\"\n    def __init__(self, ime, pari=0):\n        self.ime = ime\n        self.pari = pari\n\n    def iztegli(self, suma):\n        if suma > self.pari:\n            print(\"Няма достатъчно пари\")\n            return\n        self.pari -= suma\n    @property\n    def ima(self):\n        return self.pari > 0\ns = Smetka(\"Ана\", 5)\ns.iztegli(10)\nprint(s.pari)\n"
	for name, c := range map[string]struct {
		code   string
		blocks []string
		want   string // "" for no version
		parts  []string
	}{
		"the whole program":                   {code: bill, blocks: []string{whole}, want: whole},
		"one function":                        {code: bill, blocks: []string{fixed}, want: withFixed, parts: []string{"razdeli"}},
		"one function, moved to the right":    {code: bill, blocks: []string{"  def razdeli(suma, hora):\n      if hora == 0:\n          return 0\n      return round(suma / hora, 2)\n"}, want: "import csv\n\ndef razdeli(suma, hora):\n    if hora == 0:\n        return 0\n    return round(suma / hora, 2)\n" + withFixed[len("import csv\n\n# сметка\n"+fixed):], parts: []string{"razdeli"}},
		"with an example of its use":          {code: bill, blocks: []string{fixed + "\nsuma = 100\nrezultat = razdeli(suma, 0)\nprint(rezultat)\n"}, want: withFixed, parts: []string{"razdeli"}},
		"the old one, then the new one":       {code: bill, blocks: []string{"def razdeli(suma, hora):\n    return round(suma / hora, 2)\n", fixed}, want: withFixed, parts: []string{"razdeli"}},
		"with what it needs":                  {code: bill, blocks: []string{"import math\nimport csv\nNAI_MALKO = 1\ndef razdeli(suma, hora):\n    return krygli(suma / max(NAI_MALKO, hora))\n\ndef krygli(x):\n    return math.ceil(x)\n"}, parts: []string{"razdeli"}, want: "import csv\n\n# сметка\nimport math\nNAI_MALKO = 1\ndef razdeli(suma, hora):\n    return krygli(suma / max(NAI_MALKO, hora))\ndef krygli(x):\n    return math.ceil(x)\n" + withFixed[len("import csv\n\n# сметка\n"+fixed):]},
		"one value":                           {code: "a = 5\nb = 0\nprint(a / b, 'готово', a, 'край', b)\n", blocks: []string{"b = 1\n"}, want: "a = 5\nb = 1\nprint(a / b, 'готово', a, 'край', b)\n", parts: []string{"b"}},
		"a method without its class":          {code: bank, blocks: []string{iztegli}, want: inBank, parts: []string{"iztegli"}},
		"a class with one of its methods":     {code: bank, blocks: []string{"class Smetka:\n    # ... останалото е същото\n\n    def iztegli(self, suma):\n        if suma > self.pari:\n            print(\"Няма достатъчно пари\")\n            return\n        self.pari -= suma\n"}, want: inBank, parts: []string{"iztegli"}},
		"corrected twice":                     {code: bill, blocks: []string{fixed, "def pokaji(x):\n    print(x)\n"}, want: withFixed[:len("import csv\n\n# сметка\n"+fixed)] + "def pokaji(x):\n    print(x)\nsuma" + withFixed[len("import csv\n\n# сметка\n"+fixed)+len("def pokaji(x):\n    print(\"Всеки плаща\", x, \"евро\")\n\nsuma"):], parts: []string{"razdeli", "pokaji"}},
		"whole, then a part of it":            {code: bill, blocks: []string{whole, "def pokaji(x):\n    print(x)\n"}, want: "def razdeli(suma, hora):\n    return round(suma / hora, 2) if hora else 0\n\ndef pokaji(x):\n    print(x)\n" + whole[len("def razdeli(suma, hora):\n    return round(suma / hora, 2) if hora else 0\n\ndef pokaji(x):\n    print(\"Всеки плаща\", x, \"евро\")\n\n"):]},
		"what Python cannot read":             {code: "ime = 'Вики'\nif ime:\n    print('Здравей', str(ime)\nelse:\n    print('Няма име')\n", blocks: []string{"ime = 'Вики'\nif ime:\n    print('Здравей', str(ime))\nelse:\n    print('Няма име')\n"}, want: "ime = 'Вики'\nif ime:\n    print('Здравей', str(ime))\nelse:\n    print('Няма име')\n"},
		"a function above a bracket not shut": {code: "print('a', (1, 2)\n\ndef f(x):\n    return x / 0\n\nf(1)\n", blocks: []string{"def f(x):\n    return x\n"}, want: "print('a', (1, 2)\n\ndef f(x):\n    return x\nf(1)\n", parts: []string{"f"}},

		"the code as it was":                 {code: bill, blocks: []string{bill, "# същото\ndef pokaji(x):\n    print(\"Всеки плаща\", x, \"евро\")\n"}},
		"one line of it":                     {code: bill, blocks: []string{"return round(suma / max(1, hora), 2)\n"}},
		"a value and what cannot be put":     {code: bill, blocks: []string{"hora = int(input(\"Колко души сте? \"))\nif hora == 0:\n    print(\"Няма никого\")\n"}},
		"a value that is set twice":          {code: "x = 1\nprint(x)\nx = 2\nprint(x, 'край', 'на', 'всичко')\n", blocks: []string{"x = 3\n"}},
		"another program":                    {code: bill, blocks: []string{"def pozdrav(ime):\n    print(\"Здравей\", ime)\n\npozdrav(\"Ана\")\n"}},
		"another small program":              {code: "print(1 / 0)\n", blocks: []string{"print(\"Здравей, свят\")\n"}},
		"a function that was left out":       {code: bill, blocks: []string{"def razdeli(suma, hora):\n    # ... същото\n    return 0\n"}},
		"a method two classes have":          {code: "class A:\n    def f(self): return 1\nclass B:\n    def f(self): return 2\n", blocks: []string{"def f(self): return 3\n"}},
		"a new function for his program":     {code: bill, blocks: []string{"def zapishi(x):\n    open('a.txt', 'w').write(x)\n"}},
		"all its functions and not the rest": {code: "def f(n):\n    return n / 0\nprint(f(1))\n", blocks: []string{"def f(n):\n    return n / 1\n"}, want: "def f(n):\n    return n / 1\nprint(f(1))\n", parts: []string{"f"}},
		"a script that was shortened":        {code: "a = 5\nb = 0\nprint(a / b)\nprint(a)\n", blocks: []string{"a = 5\nb = 1\nprint(a / b)\n# ... останалото е същото\n"}},
		"nothing":                            {code: bill},
	} {
		t.Run(name, func(t *testing.T) {
			v, ok := Mend(c.code, c.blocks)
			assert.Equal(t, c.want != "", ok, v.Text)
			if ok {
				assert.Equal(t, bare(c.want), bare(v.Text))
				assert.Equal(t, c.parts, v.Parts)
			}
		})
	}
}
