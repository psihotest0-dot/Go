package codeanswers

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// One reference of each style, as they are printed (public works).
func TestTheTitleOfAReferenceIsReadInEveryStyle(t *testing.T) {
	for line, want := range map[string]Reference{
		"Walker, M. P., & van der Helm, E. (2009). Overnight therapy? The role of sleep in emotional brain processing. Psychological Bulletin, 135(5), 731–748.": {Title: "Overnight therapy? The role of sleep in emotional brain processing", Year: "2009"},
		"Xie, L., Kang, H., Xu, Q., et al. (2013). Sleep drives metabolite clearance from the adult brain. Science, 342(6156), 373–377. https://doi.org/10.1126/science.1241224": {
			Title: "Sleep drives metabolite clearance from the adult brain", Year: "2013", DOI: "10.1126/science.1241224", Link: "https://doi.org/10.1126/science.1241224"},
		"Baumeister, R. F. (1998). Is the active self limited? Journal of Personality, 74(5), 1252–1265.": {Title: "Is the active self limited?", Year: "1998"},
		"[1] A. Vaswani et al., \"Attention is all you need,\" in Proc. NeurIPS, 2017, pp. 5998–6008.":    {Title: "Attention is all you need", Year: "2017"},
		"[4] D. P. Kingma and J. Ba, \"Adam: A method for stochastic optimization,\" arXiv:1412.6980, 2014.": {
			Title: "Adam: A method for stochastic optimization", Year: "2014", Link: "https://arxiv.org/abs/1412.6980"},
		"1. Ford ES, Cunningham TJ, Croft JB. Trends in sleep duration among U.S. adults from 1985 to 2012. Sleep. 2015;38(5):829-832.": {Title: "Trends in sleep duration among U.S. adults from 1985 to 2012", Year: "2015"},
		"3. FitzGerald JD, Dalbeth N, et al. 2020 American College of Rheumatology Guideline for the Management of Gout. Arthritis Care Res. 2020;72(6):744-760. doi:10.1002/acr.24180": {
			Title: "2020 American College of Rheumatology Guideline for the Management of Gout", Year: "2020", DOI: "10.1002/acr.24180"},
		"Kahneman, Daniel. Thinking, Fast and Slow. Farrar, Straus and Giroux, 2011.":                                        {Title: "Thinking, Fast and Slow", Year: "2011"},
		"Tversky, Amos, and Daniel Kahneman. 1974. “Judgment under Uncertainty: Heuristics and Biases.” Science 185 (4157).": {Title: "Judgment under Uncertainty: Heuristics and Biases", Year: "1974"},
		"Канеман, Д. Мислене, бързо и бавно. София: Изток-Запад, 2012.":                                                      {Title: "Мислене, бързо и бавно", Year: "2012"},
		"Иванов, И., Петрова, М. Влияние на съня върху паметта. // Психологически изследвания, 2018, № 2, с. 15-28.":         {Title: "Влияние на съня върху паметта", Year: "2018"},
		"Matthew Walker - Why We Sleep (2017)":            {Title: "Why We Sleep", Year: "2017"},
		"Attention Is All You Need, Vaswani et al., 2017": {Title: "Attention Is All You Need", Year: "2017"},
		"Momentum Crashes (Daniel & Moskowitz, 2016)":     {Title: "Momentum Crashes", Year: "2016"},
		"10.1126/science.1241224":                         {DOI: "10.1126/science.1241224"},
		"arXiv:1706.03762":                                {Link: "https://arxiv.org/abs/1706.03762"},
		// Names only, as in the list of 2026-11-21: no title is made up.
		"Sullivan, Timmermann, White (1999)":     {Year: "1999"},
		"Ang, Hodrick, Xing, Zhang et al., 2006": {Year: "2006"},
		"Иванов, И. Влияние на съня // Психологически изследвания, 2018, № 2": {Title: "Влияние на съня", Year: "2018"},
	} {
		refs := parseReferences(line)
		require.Len(t, refs, 1, line)
		refs[0].Text = ""
		assert.Equal(t, want, refs[0], line)
	}
	for _, line := range []string{
		"- Днес ми беше тежко, не спах до 3 (пак)", "- купи хляб, мляко и сирене", "- през 2019 сменихме климатика",
		"- Иван, Мария и Петър идват в събота", "1. Да се обадя на майка ми. Тя е на 74. После да платя тока.",
		"2. Срещата е на 12.01.2027 в офиса. Донеси документите.", "Иванов, И. Купи хляб. И мляко.",
	} {
		assert.Empty(t, parseReferences(line), line)
	}
}

func TestTheSurnamesOfAReferenceAreWithoutInitials(t *testing.T) {
	names := func(line string) []string { return Surnames(parseReferences(line)[0]) }
	assert.Equal(t, []string{"Ford", "Cunningham", "Croft"}, names("Ford ES, Cunningham TJ, Croft JB. Trends in sleep duration. Sleep. 2015;38(5):829-832."))
	assert.Equal(t, []string{"Walker"}, names("Matthew Walker - Why We Sleep (2017)"), "the given name is no surname")
	assert.Equal(t, []string{"Devlin", "Chang", "Lee"}, names("J. Devlin, M.-W. Chang, and K. Lee, “BERT: Pre-training of transformers,” 2019."))
}

func TestAnEntryCutByAPDFIsJoined(t *testing.T) {
	refs := parseReferences("References\n1. Walker, M. P. (2009). The role of sleep in emotional brain pro-\ncessing. Psychological Bulletin, 135(5), 731.\n" +
		"2. Irwin, M. R. (2015). Why sleep is important for health\nand for the mind. Annual Review of Psychology, in print\n\nКажи ми кои ги има")
	require.Len(t, refs, 2)
	assert.Equal(t, "The role of sleep in emotional brain processing", refs[0].Title)
	assert.Equal(t, "Why sleep is important for health and for the mind", refs[1].Title)
	assert.NotContains(t, refs[1].Text, "Кажи", "a blank line ends the entry")
	refs = parseReferences("1. Walker, M. P. (2009). The role of sleep in emotional brain processing. Psychological Bulletin, 135(5), 731.\nКажи ми дали я има")
	require.Len(t, refs, 1)
	assert.NotContains(t, refs[0].Text, "Кажи", "so does a full stop")
	refs = parseReferences("3. FitzGerald JD, Dalbeth N. Guideline for the Management of Gout. Arthritis Care Res. 2020;72(6):744-760. doi:10.1002/acr.24180\n" +
		"Granovetter, Mark S. 1973. “The Strength of Weak Ties.” American Journal of Sociology 78 (6).")
	require.Len(t, refs, 2, "a DOI ends its entry")
	assert.Equal(t, []string{"Granovetter", "Mark"}, Surnames(refs[1]))
}
