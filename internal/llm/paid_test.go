package llm

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
)

func capturedLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, nil)), &buf
}

// The master switch is off by default and then nothing is paid, whatever else is set.
func TestNothingIsPaidWhileTheMasterSwitchIsOff(t *testing.T) {
	for _, setting := range []string{"", "local", "deepseek"} {
		logger, logs := capturedLogger()
		cfg := &config.Config{OracleLLM: setting, LibraryLLM: setting, DeepSeekAPIKey: "a-key"}

		paid, err := NewPaid(cfg, logger)

		require.NoError(t, err, setting)
		assert.Nil(t, paid, "PAID_LLM_ENABLED is false, ORACLE_LLM=LIBRARY_LLM=%q: no paid provider", setting)
		if setting == "deepseek" {
			assert.Contains(t, logs.String(), "ignored", "the owner is told that the setting does nothing")
		}

		local := &MockLLM{}
		assert.Same(t, local, OracleClient(cfg, local, paid, logger), "the Oracle asks the model of the chat, as it always did")
		client, _, library := ChatClient(cfg, paid, logger)
		assert.Nil(t, client)
		assert.False(t, library)
	}
}

func TestTheMasterSwitchOpensTheProvider(t *testing.T) {
	logger, logs := capturedLogger()
	cfg := &config.Config{PaidLLMEnabled: true, DeepSeekAPIKey: "secret-key-123", PaidLLMDailyUSD: 1.5}

	paid, err := NewPaid(cfg, logger)

	require.NoError(t, err)
	require.NotNil(t, paid)
	require.NotNil(t, paid.Guard())

	local := &MockLLM{}
	oracle := OracleClient(cfg, local, paid, logger)
	client, ok := oracle.(*LemonadeClient)
	require.True(t, ok, "the Oracle gets a client of its own, not the chat's")
	assert.Equal(t, DefaultDeepSeekModel, client.model, "the cheap model unless another is named")
	assert.Equal(t, DeepSeekBaseURL, client.baseURL)

	chat, model, library := ChatClient(cfg, paid, logger)
	require.NotNil(t, chat)
	assert.Equal(t, DefaultDeepSeekModel, model)
	assert.True(t, library, "the questions to the library follow the provider unless LIBRARY_LLM=local")

	assert.Contains(t, logs.String(), "paid DeepSeek", "the owner sees in the log that money is spent")
	assert.Contains(t, logs.String(), "1.5", "and what the limit is")
	assert.NotContains(t, logs.String(), "secret-key-123", "the key is never logged")
}

// One limit for everything that uses the account: two clients cannot each spend it.
func TestTheClientsOfTheProviderShareOneLimit(t *testing.T) {
	logger, _ := capturedLogger()
	paid, err := NewPaid(&config.Config{PaidLLMEnabled: true, DeepSeekAPIKey: "k", PaidLLMDailyUSD: 1}, logger)
	require.NoError(t, err)

	oracle := OracleClient(&config.Config{PaidLLMEnabled: true, DeepSeekAPIKey: "k"}, &MockLLM{}, paid, logger).(*LemonadeClient)
	chat, _, _ := ChatClient(&config.Config{PaidLLMEnabled: true, DeepSeekAPIKey: "k"}, paid, logger)

	assert.Same(t, paid.Guard(), oracle.Spend())
	assert.Same(t, paid.Guard(), chat.(*LemonadeClient).Spend(), "the chat and the Oracle count into the same day")
}

func TestTheModelsCanBeNamed(t *testing.T) {
	logger, _ := capturedLogger()
	cfg := &config.Config{PaidLLMEnabled: true, DeepSeekAPIKey: "k", PaidLLMDailyUSD: 1,
		OracleLLMModel: "deepseek-v4-pro", PaidLLMModel: "deepseek-flash"}
	paid, err := NewPaid(cfg, logger)
	require.NoError(t, err)

	assert.Equal(t, "deepseek-v4-pro", OracleClient(cfg, &MockLLM{}, paid, logger).(*LemonadeClient).model)
	chat, model, _ := ChatClient(cfg, paid, logger)
	assert.Equal(t, "deepseek-flash", model)
	assert.Equal(t, "deepseek-flash", chat.(*LemonadeClient).model)
}

// ORACLE_LLM=local keeps the Oracle on the local model even when the paid one is on (while the
// bot's judge is still on the first period), and LIBRARY_LLM=local does the same for the library.
func TestEachPurposeCanStayLocalWhilePaidIsOn(t *testing.T) {
	logger, _ := capturedLogger()
	cfg := &config.Config{PaidLLMEnabled: true, OracleLLM: "local", LibraryLLM: "local", DeepSeekAPIKey: "k", PaidLLMDailyUSD: 1}
	paid, err := NewPaid(cfg, logger)
	require.NoError(t, err)

	local := &MockLLM{}
	assert.Same(t, local, OracleClient(cfg, local, paid, logger), "the Oracle is untouched")
	chat, _, library := ChatClient(cfg, paid, logger)
	assert.NotNil(t, chat, "the button of the client still has a cloud to send to")
	assert.False(t, library, "but the library questions do not go there on their own")
}

func TestThePaidProviderNeedsTheKey(t *testing.T) {
	logger, _ := capturedLogger()

	_, err := NewPaid(&config.Config{PaidLLMEnabled: true}, logger)

	require.Error(t, err, "no quiet fall back to the local model: the owner asked for the other one")
	assert.Contains(t, err.Error(), "DEEPSEEK_API_KEY")
}

func TestTheExplanationsAboutHealthNeedThePaidModel(t *testing.T) {
	logger, logs := capturedLogger()

	paid, err := NewPaid(&config.Config{ExplainLLM: "health"}, logger)
	require.NoError(t, err)
	assert.Nil(t, paid)
	assert.Contains(t, logs.String(), "is ignored", "said in the log: everything stays on the local model")

	paid, err = NewPaid(&config.Config{PaidLLMEnabled: true, ExplainLLM: "health", DeepSeekAPIKey: "k"}, logger)
	require.NoError(t, err)
	assert.NotNil(t, paid)
}

// GUIDE_LLM: the local model writes the guides unless the owner has turned the paid one on.
func TestTheGuidesArePaidOnlyWhenTheirSwitchSaysSo(t *testing.T) {
	for setting, on := range map[string]bool{"": false, "local": false, "deepseek": true} {
		logger, logs := capturedLogger()
		cfg := &config.Config{PaidLLMEnabled: true, DeepSeekAPIKey: "k", GuideLLM: setting}
		paid, err := NewPaid(cfg, logger)
		require.NoError(t, err)
		assert.Equal(t, on, GuideClient(cfg, paid, logger) != nil, setting)
		assert.Equal(t, on, strings.Contains(logs.String(), "the guides from the internet"), setting)
		assert.Nil(t, GuideClient(cfg, nil, logger), "there is no paid model")
	}
	logger, logs := capturedLogger()
	_, err := NewPaid(&config.Config{GuideLLM: "deepseek"}, logger)
	require.NoError(t, err)
	assert.Contains(t, logs.String(), "is ignored")
}

// PROJECT_LLM: the local model writes the plans of a business unless the owner has turned the paid one on.
func TestThePlansOfABusinessArePaidOnlyWhenTheirSwitchSaysSo(t *testing.T) {
	for setting, on := range map[string]bool{"": false, "local": false, "deepseek": true} {
		logger, _ := capturedLogger()
		cfg := &config.Config{PaidLLMEnabled: true, DeepSeekAPIKey: "k", ProjectLLM: setting}
		paid, err := NewPaid(cfg, logger)
		require.NoError(t, err)
		assert.Equal(t, on, ProjectClient(cfg, paid, logger) != nil, setting)
		assert.Nil(t, ProjectClient(cfg, nil, logger), "there is no paid model")
		assert.Nil(t, GuideClient(cfg, paid, logger), "the guides have a switch of their own")
	}
	logger, logs := capturedLogger()
	_, err := NewPaid(&config.Config{ProjectLLM: "deepseek"}, logger)
	require.NoError(t, err)
	assert.Contains(t, logs.String(), "is ignored")
}

// PROGRAM_LLM: the same for the programs the person orders.
func TestTheProgramsArePaidOnlyWhenTheirSwitchSaysSo(t *testing.T) {
	for setting, on := range map[string]bool{"": false, "local": false, "deepseek": true} {
		logger, _ := capturedLogger()
		cfg := &config.Config{PaidLLMEnabled: true, DeepSeekAPIKey: "k", ProgramLLM: setting}
		paid, err := NewPaid(cfg, logger)
		require.NoError(t, err)
		assert.Equal(t, on, ProgramClient(cfg, paid, logger) != nil, setting)
		assert.Nil(t, ProgramClient(cfg, nil, logger), "there is no paid model")
		assert.Nil(t, ProjectClient(cfg, paid, logger), "the plans have a switch of their own")
	}
	logger, logs := capturedLogger()
	_, err := NewPaid(&config.Config{ProgramLLM: "deepseek"}, logger)
	require.NoError(t, err)
	assert.Contains(t, logs.String(), "is ignored")
}

// BOOK_LLM: the same for the summary of a whole book.
func TestTheBooksArePaidOnlyWhenTheirSwitchSaysSo(t *testing.T) {
	for setting, on := range map[string]bool{"": false, "local": false, "deepseek": true} {
		logger, _ := capturedLogger()
		cfg := &config.Config{PaidLLMEnabled: true, DeepSeekAPIKey: "k", BookLLM: setting}
		paid, err := NewPaid(cfg, logger)
		require.NoError(t, err)
		assert.Equal(t, on, BookClient(cfg, paid, logger) != nil, setting)
		assert.Nil(t, BookClient(cfg, nil, logger), "there is no paid model")
		assert.Nil(t, GuideClient(cfg, paid, logger), "the guides have a switch of their own")
	}
}

// CODE_PROJECT_LLM: without it nobody answers about a project of code.
func TestTheProjectsOfCodeAreAnsweredOnlyWhenTheirSwitchSaysSo(t *testing.T) {
	for setting, on := range map[string]bool{"": false, "local": false, "deepseek": true} {
		logger, _ := capturedLogger()
		cfg := &config.Config{PaidLLMEnabled: true, DeepSeekAPIKey: "k", CodeProjectLLM: setting}
		paid, err := NewPaid(cfg, logger)
		require.NoError(t, err)
		assert.Equal(t, on, CodeProjectClient(cfg, paid, logger) != nil, setting)
		assert.Nil(t, CodeProjectClient(cfg, nil, logger), "there is no paid model")
	}
}

// PAID_LLM_ENABLED=false is the one brake of all the switches, and the log says that they do nothing.
func TestTheMasterSwitchTurnsEveryFunctionOff(t *testing.T) {
	for _, cfg := range []*config.Config{{BookLLM: "deepseek"}, {CodeLLM: "deepseek"}, {WebLLM: "deepseek"}, {AnalyzeLLM: "deepseek"}, {CodeProjectLLM: "deepseek"}} {
		logger, logs := capturedLogger()
		paid, err := NewPaid(cfg, logger)
		require.NoError(t, err)
		assert.Nil(t, paid)
		assert.Contains(t, logs.String(), "is ignored")
	}
}

func TestAnUnknownSettingStopsTheStartEvenWhileOff(t *testing.T) {
	logger, _ := capturedLogger()

	for _, enabled := range []bool{false, true} {
		for _, cfg := range []*config.Config{
			{PaidLLMEnabled: enabled, OracleLLM: "depseek", DeepSeekAPIKey: "k"},
			{PaidLLMEnabled: enabled, LibraryLLM: "cloud", DeepSeekAPIKey: "k"},
			{PaidLLMEnabled: enabled, ExplainLLM: "cloud", DeepSeekAPIKey: "k"},
			{PaidLLMEnabled: enabled, LibraryLLM: "health", DeepSeekAPIKey: "k"},
			{PaidLLMEnabled: enabled, GuideLLM: "health", DeepSeekAPIKey: "k"},
			{PaidLLMEnabled: enabled, ProjectLLM: "health", DeepSeekAPIKey: "k"},
			{PaidLLMEnabled: enabled, ProgramLLM: "health", DeepSeekAPIKey: "k"},
			{PaidLLMEnabled: enabled, CodeLLM: "cloud", DeepSeekAPIKey: "k"},
			{PaidLLMEnabled: enabled, WebLLM: "cloud", DeepSeekAPIKey: "k"},
			{PaidLLMEnabled: enabled, AnalyzeLLM: "cloud", DeepSeekAPIKey: "k"},
			{PaidLLMEnabled: enabled, BookLLM: "cloud", DeepSeekAPIKey: "k"},
			{PaidLLMEnabled: enabled, TelegramLLM: "lokal", DeepSeekAPIKey: "k"},
			{PaidLLMEnabled: enabled, TelegramLLM: "deepseek", DeepSeekAPIKey: "k"},
		} {
			_, err := NewPaid(cfg, logger)

			require.Error(t, err, "a typo must not pick a model (enabled=%v)", enabled)
		}
	}
}

// TELEGRAM_LLM takes auto (or nothing) and local; both leave the provider as it is.
func TestTelegramSettingTakesAutoAndLocal(t *testing.T) {
	logger, _ := capturedLogger()

	for _, setting := range []string{"", "auto", "local"} {
		paid, err := NewPaid(&config.Config{PaidLLMEnabled: true, TelegramLLM: setting, DeepSeekAPIKey: "k", PaidLLMDailyUSD: 1}, logger)

		require.NoError(t, err, "TELEGRAM_LLM=%q", setting)
		require.NotNil(t, paid)
	}
}
