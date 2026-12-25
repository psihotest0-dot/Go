package program

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNumbersAreAmounts(t *testing.T) {
	for text, want := range map[string][]float64{
		"общо 6,75 € за 3 броя":                     {6.75, 3},
		"Ани: 66.67; Боби: -33,33":                  {66.67, -33.33},
		"от 5-10 на 2027-01-11 в 10:30, 25.12.2026": {5, 10},
		"1. Хляб\n2. Мляко":                         nil,
		"(−4)":                                      {-4},
		"":                                          nil,
	} {
		assert.Equal(t, want, Numbers(text), text)
	}
}

func TestAnExampleIsCheckedWhenItsNumbersAreInItsCheck(t *testing.T) {
	checks := `class T(unittest.TestCase):
    def test_example_1(self):
        self.assertIn("6,75", run("prodai", "3"))

    def test_example_2(self):
        out = run("prodai", "20")
        self.assertIn("няма толкова", out)

    def test_other(self):
        self.assertIn("40", run())
`
	examples := []Example{{Do: "Продаваш 3 броя", Get: "общо 6.75 €"}, {Do: "Продаваш 20", Get: "остават 15"}, {Do: "Вписваш 0", Get: "казва, че не може"}}
	part := &Part{Order: &Order{Shown: examples}, Files: []File{{Name: CheckFile, Text: checks}}}
	assert.Equal(t, []int{1, 2}, part.Unchecked(), "the 15 is not in its check, the third has none")

	// The checks of an earlier order stay in the file: the names of the new ones go on after them.
	assert.Equal(t, []string{"test_example_3", "test_example_4"}, ExampleChecks(2, part.Files))
	assert.Equal(t, []string{"test_example_1"}, ExampleChecks(1, nil))
	part.Order = part.Order.Changed(&Change{Was: part.Files, Shown: examples[2:]})
	assert.Equal(t, []int{0}, part.Unchecked())
	part.Files = []File{{Name: CheckFile, Text: checks + "    def test_example_3(self):\n        self.assertIn('не може', run('0'))\n"}}
	assert.Empty(t, part.Unchecked())
	assert.Empty(t, (&Part{Order: &Order{}}).Unchecked())
}
