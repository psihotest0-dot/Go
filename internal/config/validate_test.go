package config

import (
	"strings"
	"testing"
)

// valid is a configuration as Load gives it with nothing set.
func valid() *Config {
	return &Config{LLMSlots: DefaultLLMSlots, LLMBackgroundSlots: DefaultLLMBackgroundSlots}
}

func TestNothingSetIsValid(t *testing.T) {
	warnings, err := valid().Validate()
	if err != nil || len(warnings) != 0 {
		t.Fatalf("Validate() = %v, %v; want nothing", warnings, err)
	}
}

func TestEveryKnownModelNameIsValid(t *testing.T) {
	for _, model := range []string{"", "local", "deepseek"} {
		for _, telegram := range []string{"", "auto", "local"} {
			c := valid()
			c.OracleLLM, c.LibraryLLM, c.ExplainLLM, c.TelegramLLM = model, model, model, telegram
			c.PaidLLMEnabled, c.DeepSeekAPIKey = true, "key"
			if _, err := c.Validate(); err != nil {
				t.Errorf("model %q, telegram %q: %v", model, telegram, err)
			}
		}
	}
}

// P98: a typo must not choose a model, and every problem is said at once, not one per start.
func TestEveryProblemStopsTheStartAtOnce(t *testing.T) {
	c := valid()
	c.OracleLLM, c.LibraryLLM, c.ExplainLLM, c.TelegramLLM = "deepsek", "locale", "cloud", "lokal"
	c.PaidLLMEnabled = true

	_, err := c.Validate()
	if err == nil {
		t.Fatal("Validate() = nil, want the problems")
	}
	for _, want := range []string{`ORACLE_LLM="deepsek"`, `LIBRARY_LLM="locale"`, `EXPLAIN_LLM="cloud"`, `TELEGRAM_LLM="lokal"`, "needs DEEPSEEK_API_KEY"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error does not say %q:\n%v", want, err)
		}
	}
}

func TestThePaidModelOffNeedsNoKey(t *testing.T) {
	c := valid()
	c.OracleLLM = "deepseek"
	if _, err := c.Validate(); err != nil {
		t.Fatalf("Validate() = %v; NewPaid ignores deepseek while PAID_LLM_ENABLED is off", err)
	}
}

func TestASwitchThatNeedsAnotherOneWarns(t *testing.T) {
	cases := []struct {
		name  string
		set   func(*Config)
		mend  func(*Config)
		words string
	}{
		{"task run", func(c *Config) { c.TaskRunEnabled = true }, func(c *Config) { c.FilesEnabled = true }, "TASK_RUN_ENABLED does nothing without FILES_ENABLED"},
		{"bills report", func(c *Config) { c.BillsReportEnabled = true }, func(c *Config) { c.BillsEnabled = true }, "BILLS_REPORT_ENABLED does nothing without BILLS_ENABLED"},
		{"photo ocr", func(c *Config) { c.PhotoOCREnabled = true }, func(c *Config) { c.BillsEnabled = true }, "PHOTO_OCR_ENABLED does nothing without BILLS_ENABLED"},
		{"digest", func(c *Config) { c.DigestEnabled = true }, func(c *Config) { c.RemindersEnabled = true }, "DIGEST_ENABLED does nothing without REMINDERS_ENABLED"},
		{"wayback, local fetch", func(c *Config) { c.WaybackEnabled = true }, func(c *Config) { c.WebFetchLocalEnabled = true }, "WAYBACK_ENABLED does nothing without"},
		{"wayback, library add", func(c *Config) { c.WaybackEnabled = true }, func(c *Config) { c.LibraryAddEnabled = true }, "WAYBACK_ENABLED does nothing without"},
		{"slots", func(c *Config) { c.LLMBackgroundSlots = 3 }, func(c *Config) { c.LLMSlots = 3 }, "LLM_BACKGROUND_SLOTS=3 is more than LLM_SLOTS=2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := valid()
			tc.set(c)
			warnings, err := c.Validate()
			if err != nil {
				t.Fatalf("a warning stopped the start: %v", err)
			}
			if len(warnings) != 1 || !strings.Contains(warnings[0], tc.words) {
				t.Fatalf("warnings = %q, want one with %q", warnings, tc.words)
			}

			tc.mend(c)
			if warnings, _ := c.Validate(); len(warnings) != 0 {
				t.Fatalf("with the other switch on: warnings = %q, want none", warnings)
			}
		})
	}
}
