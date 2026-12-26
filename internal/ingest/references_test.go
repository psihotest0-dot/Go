package ingest

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Lists of works as they stand in the books of the library, made up here in the same form.
func TestAListOfLiteratureIsKnown(t *testing.T) {
	for name, text := range map[string]string{
		"articles": `of self in development. Child Things (2019), 60(1), 70–76. https://doi.org/10.1000/j.1 Petrova, S., & Brown, T. (2021). Explaining variation in ` +
			`mirror self-recognition: New insights into the ontogeny of self-awareness. Journal of Things, 12(3), 415–444.`,
		"the author first, the year last": `Medina V. and Garcia J. A Survey of Migration Mechanisms. ACM Surveys, 46(3):30, Jan. 2014. Cited on 158 ` +
			`Mehta N. and Phadke S. Towards A Taxonomy Of Connectors. In 22nd Conference on Engineering, pp. 178–187, June 2000.`,
		"books in Bulgarian": `Витгенщайн, Лудвиг. Синята книга. Прев. Б. Моллов. София: Критика и хуманизъм, 2006. Декарт, Рене. ` +
			`Правила за ръководство на ума. Прев. Д. Меламед. София: Наука и изкуство, 1978.`,
		"notes with the same book": `[3] Шопенхауер, Артур. Афоризми. С., 1991, с. 53 ↑ [4] Шопенхауер, Артур. Афоризми. С., 1991, с. 54 ↑ [5] Пак там, с. 71 ↑`,
		"annotated": `Sealey, Raphael, A History of the Greek City States, New York: 1977. Един интересен анализ, който преразглежда по-старите схващания. ` +
			`Burn, A. R. The Lyric Age of Greece, London: 1961. Едно интересно въведение в 7–6 в. пр.Хр.`,
	} {
		assert.True(t, Literature(text), name)
	}
}

func TestATextThatSaysSomethingIsNoListOfLiterature(t *testing.T) {
	for name, text := range map[string]string{
		"names its sources in brackets": `Serotonin exacerbates depressive symptoms in individuals in remission (Moreno et al., 1999; Moreno et al., 2000). ` +
			`Lastly, a variant in the gene has been associated with a higher risk (Caspi et al., 2003; Patel & Brown, 2024).`,
		"history": `През 1923 г. той заминава за Париж, а през 1925 г. се връща в София. В 1931 г. излиза първата му книга, която никой не купува.`,
		"a table of years": `Exports 2023: 59.029 billion (2023 est.) Exports 2022: 57.485 billion (2022 est.) Exports 2021: 55.1 billion (2021 est.) ` +
			`Exports 2020: 54.2 billion (2020 est.) https://example.org/a`,
		"a task": `PA 5. Volunteer Inc. issued bonds on July 1, 2018. Prepare entries for the following. A. July 1, 2018 B. December 31, 2018 C. June 30, 2019`,
		"a caption": `Beginning in 2007 until 2012 there was a decline (Source: https://example.org/a), and from 2013 the rate has grown again ` +
			`(Source: https://example.org/b; http://example.org/c).`,
		"a thought before the notes": `Всичко това показва, че нашите цели, заченати още в детството, се дооформят от съвместното ни съществуване и от това, което ` +
			`успяваме да направим с другите; затова животът ни е подчинен на цели, които човек сменя, щом разбере, че не води доникъде онова, което прави. ` +
			`[2] Адлер, А. Човекознание. С., 1995, с. 22 ↑ [3] Адлер, А. Човекознание. С., 1995, с. 25 ↑`,
		"nothing": ``,
	} {
		assert.False(t, Literature(text), name)
	}
}
