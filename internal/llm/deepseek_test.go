package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/metrics"
)

func counter(t *testing.T, c prometheus.Counter) float64 {
	t.Helper()
	var m dto.Metric
	require.NoError(t, c.Write(&m))
	return m.GetCounter().GetValue()
}

// A reply the way DeepSeek writes it: the usage tells which input came from its cache.
const deepSeekReply = `{"id":"1","object":"chat.completion","model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"{\"verdict\":\"HOLD\",\"reason\":\"x\"}"},"finish_reason":"stop"}],` +
	`"usage":{"prompt_tokens":1000,"completion_tokens":50,"total_tokens":1050,"prompt_cache_hit_tokens":300,"prompt_cache_miss_tokens":700}}`

func TestDeepSeekRequestBody(t *testing.T) {
	in := `{"model":"m","messages":[{"role":"user","content":"hi"}],"top_k":40,"temperature":0.2,` +
		`"chat_template_kwargs":{"enable_thinking":false},` +
		`"response_format":{"type":"json_schema","json_schema":{"name":"x","schema":{"type":"object"}}}}`

	out, err := deepSeekRequestBody([]byte(in))

	require.NoError(t, err)
	var body map[string]any
	require.NoError(t, json.Unmarshal(out, &body))
	assert.NotContains(t, body, "chat_template_kwargs", "only llama-server knows it")
	assert.NotContains(t, body, "top_k")
	assert.Equal(t, map[string]any{"type": "disabled"}, body["thinking"], "thinking is on by default and then needs reasoning_content back")
	assert.Equal(t, map[string]any{"type": "json_object"}, body["response_format"])
	assert.Equal(t, "m", body["model"])
	assert.EqualValues(t, 0.2, body["temperature"], "the rest goes on as it was")
}

func TestDeepSeekRequestBodyLeavesAPlainRequestAlone(t *testing.T) {
	out, err := deepSeekRequestBody([]byte(`{"model":"m","messages":[],"stream":true}`))

	require.NoError(t, err)
	var body map[string]any
	require.NoError(t, json.Unmarshal(out, &body))
	assert.NotContains(t, body, "response_format")
	assert.Equal(t, true, body["stream"])
}

func TestDeepSeekRequestBodyRefusesWhatIsNotJSON(t *testing.T) {
	_, err := deepSeekRequestBody([]byte(`not json`))
	assert.Error(t, err)
}

// What goes over the wire to the paid API: the key in the header, the dialect in the body,
// the model pinned. The server here stands for api.deepseek.com.
func TestDeepSeekClientSpeaksTheDialectAndCountsTheTokens(t *testing.T) {
	var gotAuth string
	var gotBody map[string]any
	c := newTestClient(t, Options{Dialect: DialectDeepSeek, APIKey: "the-key", Model: "deepseek-flash", ForceModel: true},
		func(w http.ResponseWriter, r *http.Request) {
			gotAuth = r.Header.Get("Authorization")
			raw, _ := io.ReadAll(r.Body)
			require.NoError(t, json.Unmarshal(raw, &gotBody))
			writeJSON(w, http.StatusOK, deepSeekReply)
		})
	hit := counter(t, metrics.PaidLLMTokens.WithLabelValues("deepseek", "cache_hit"))
	miss := counter(t, metrics.PaidLLMTokens.WithLabelValues("deepseek", "cache_miss"))
	out := counter(t, metrics.PaidLLMTokens.WithLabelValues("deepseek", "output"))
	ok := counter(t, metrics.PaidLLMRequests.WithLabelValues("deepseek", "2xx"))

	type answer struct {
		Verdict string `json:"verdict"`
	}
	resp, err := c.ChatWithJSONSchema(context.Background(), userRequest("hi"), answer{})

	require.NoError(t, err)
	assert.Equal(t, "Bearer the-key", gotAuth)
	assert.Equal(t, "deepseek-flash", gotBody["model"])
	assert.Equal(t, map[string]any{"type": "disabled"}, gotBody["thinking"])
	assert.NotContains(t, gotBody, "chat_template_kwargs")
	assert.Equal(t, map[string]any{"type": "json_object"}, gotBody["response_format"])
	assert.Equal(t, "deepseek-flash", resp.Model, "the journal of the Oracle records this name")
	assert.EqualValues(t, 300, counter(t, metrics.PaidLLMTokens.WithLabelValues("deepseek", "cache_hit"))-hit)
	assert.EqualValues(t, 700, counter(t, metrics.PaidLLMTokens.WithLabelValues("deepseek", "cache_miss"))-miss)
	assert.EqualValues(t, 50, counter(t, metrics.PaidLLMTokens.WithLabelValues("deepseek", "output"))-out)
	assert.EqualValues(t, 1, counter(t, metrics.PaidLLMRequests.WithLabelValues("deepseek", "2xx"))-ok)
}

// The typed requests of the chat go through the same dialect, and a stream is counted from its last chunk.
func TestDeepSeekStreamIsRewrittenAndCounted(t *testing.T) {
	var gotBody map[string]any
	c := newTestClient(t, Options{Dialect: DialectDeepSeek, APIKey: "k", Model: "deepseek-flash", ForceModel: true},
		func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			require.NoError(t, json.Unmarshal(raw, &gotBody))
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"}}]}\n\n"+
				"data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2,\"total_tokens\":12,\"prompt_cache_hit_tokens\":6,\"prompt_cache_miss_tokens\":4}}\n\n"+
				"data: [DONE]\n\n")
		})
	hit := counter(t, metrics.PaidLLMTokens.WithLabelValues("deepseek", "cache_hit"))
	in0, out0 := estimated(t)

	req := userRequest("hi")
	req.ChatTemplateKwargs = map[string]any{"enable_thinking": false}
	stream, err := c.ChatStream(context.Background(), req)
	require.NoError(t, err)
	for {
		if _, err := stream.Recv(); err != nil {
			break
		}
	}
	require.NoError(t, stream.Close())

	assert.NotContains(t, gotBody, "chat_template_kwargs")
	assert.Equal(t, map[string]any{"type": "disabled"}, gotBody["thinking"])
	assert.EqualValues(t, 6, counter(t, metrics.PaidLLMTokens.WithLabelValues("deepseek", "cache_hit"))-hit)
	in, out := estimated(t)
	assert.Zero(t, in-in0, "a stream with its usage is not estimated")
	assert.Zero(t, out-out0)
}

func TestDeepSeekErrorIsCountedByItsClass(t *testing.T) {
	c := newTestClient(t, Options{Dialect: DialectDeepSeek, APIKey: "k", Model: "deepseek-flash", ForceModel: true},
		func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusUnauthorized, `{"error":{"message":"Authentication Fails"}}`)
		})
	before := counter(t, metrics.PaidLLMRequests.WithLabelValues("deepseek", "4xx"))
	in0, _ := estimated(t)

	_, err := c.Chat(context.Background(), userRequest("hi"))

	require.Error(t, err)
	assert.EqualValues(t, 1, counter(t, metrics.PaidLLMRequests.WithLabelValues("deepseek", "4xx"))-before)
	in, _ := estimated(t)
	assert.Zero(t, in-in0, "an error answer has no usage and costs nothing")
	assert.NotContains(t, err.Error(), "k\"", "the key is not in the error")
}

// The local client is what it was: the dummy key, the caller's request as it is, nothing counted as paid.
func TestLocalClientIsUnchangedByTheDialect(t *testing.T) {
	var gotAuth string
	var gotBody map[string]any
	c := newTestClient(t, Options{Model: "m"}, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(raw, &gotBody))
		writeJSON(w, http.StatusOK, deepSeekReply)
	})
	hit := counter(t, metrics.PaidLLMTokens.WithLabelValues("deepseek", "cache_hit"))

	req := userRequest("hi")
	req.ChatTemplateKwargs = map[string]any{"enable_thinking": false}
	_, err := c.Chat(context.Background(), req)

	require.NoError(t, err)
	assert.Equal(t, "Bearer lemonade-dummy-key", gotAuth)
	assert.Contains(t, gotBody, "chat_template_kwargs")
	assert.NotContains(t, gotBody, "thinking")
	assert.Zero(t, counter(t, metrics.PaidLLMTokens.WithLabelValues("deepseek", "cache_hit"))-hit, "a local reply is not paid")
}

// estimated reads the counters of the tokens that were estimated, not reported (P86).
func estimated(t *testing.T) (in, out float64) {
	t.Helper()
	return counter(t, metrics.PaidLLMTokens.WithLabelValues("deepseek", "cache_miss_estimated")),
		counter(t, metrics.PaidLLMTokens.WithLabelValues("deepseek", "output_estimated"))
}

// A stream the caller stops before its last chunk has no usage, yet the provider bills
// it: the request counts as input that missed the cache, the events read as the answer.
func TestAStreamStoppedBeforeItsUsageIsEstimated(t *testing.T) {
	sent := make(chan int, 1)
	c := newTestClient(t, Options{Dialect: DialectDeepSeek, APIKey: "k", Model: "deepseek-flash", ForceModel: true, Spend: NewSpendGuard(1)},
		func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			sent <- len(raw)
			w.Header().Set("Content-Type", "text/event-stream")
			for i := 0; i < 5; i++ {
				_, _ = io.WriteString(w, "data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"дума\"}}],\"usage\":null}\n\n")
			}
			w.(http.Flusher).Flush()
			<-r.Context().Done() // the rest, and the usage, never come
		})
	guard := c.Spend()
	in0, out0 := estimated(t)
	reported := counter(t, metrics.PaidLLMTokens.WithLabelValues("deepseek", "cache_miss"))

	stream, err := c.ChatStream(context.Background(), userRequest(strings.Repeat("въпрос ", 200)))
	require.NoError(t, err)
	for i := 0; i < 3; i++ {
		_, err := stream.Recv()
		require.NoError(t, err)
	}
	require.NoError(t, stream.Close())

	in, out := estimated(t)
	wantIn := float64(ceilDiv(<-sent, estimatedBytesPerToken))
	assert.Equal(t, wantIn, in-in0, "the whole request, at the price of the input that was not in the cache")
	assert.GreaterOrEqual(t, out-out0, 3.0, "at least a token for each event the caller read")
	assert.LessOrEqual(t, out-out0, 5.0*estimatedTokensPerEvent, "no more than the events that came")
	assert.InDelta(t, EstimateCost("deepseek-flash", 0, in-in0, out-out0), guard.Spent(), 1e-12)
	assert.Positive(t, guard.Spent(), "the limit of the day sees it")
	assert.Zero(t, counter(t, metrics.PaidLLMTokens.WithLabelValues("deepseek", "cache_miss"))-reported, "an estimate is not counted as reported")
}

// A plain reply that came whole but without its usage is estimated from its bytes.
func TestAPlainReplyWithoutUsageIsEstimatedFromItsBytes(t *testing.T) {
	const reply = `{"id":"1","object":"chat.completion","model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"HOLD"},"finish_reason":"stop"}]}`
	c := newTestClient(t, Options{Dialect: DialectDeepSeek, APIKey: "k", Model: "deepseek-flash", ForceModel: true, Spend: NewSpendGuard(1)},
		func(w http.ResponseWriter, r *http.Request) { writeJSON(w, http.StatusOK, reply) })
	_, out0 := estimated(t)

	_, err := c.Chat(context.Background(), userRequest("hi"))

	require.NoError(t, err)
	_, out := estimated(t)
	assert.Equal(t, float64(ceilDiv(len(reply), estimatedBytesPerToken)), out-out0)
	assert.Positive(t, c.Spend().Spent())
}

// A request the caller gave up before any answer may be at the provider already: its
// input is counted. One that never got out (no server) is not.
func TestARequestGivenUpWhileWaitingCountsItsInput(t *testing.T) {
	c := newTestClient(t, Options{Dialect: DialectDeepSeek, APIKey: "k", Model: "deepseek-flash", ForceModel: true, Spend: NewSpendGuard(1)},
		func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.ReadAll(r.Body)
			<-r.Context().Done()
		})
	in0, out0 := estimated(t)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	_, err := c.Chat(ctx, userRequest("hi"))

	require.Error(t, err)
	in, out := estimated(t)
	assert.Positive(t, in-in0)
	assert.Zero(t, out-out0, "no answer came")
	assert.Positive(t, c.Spend().Spent())

	// No server at all: the network error is not a bill.
	dead := NewLemonadeClientWithOptions(Options{Dialect: DialectDeepSeek, APIKey: "k", Model: "deepseek-flash", ForceModel: true,
		Spend: NewSpendGuard(1), BaseURL: "http://127.0.0.1:1/v1"})
	dead.retryBaseDelay = time.Millisecond
	_, err = dead.Chat(context.Background(), userRequest("hi"))
	require.Error(t, err)
	assert.Zero(t, dead.Spend().Spent())
}

// The provider has the request and says nothing: it may bill it, so it is counted in the limit of the day and
// not sent again (it was sent three times and none was counted, the reading of the code of 2026-12-27).
func TestAPaidRequestLeftUnansweredIsCountedAndNotSentAgain(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, Options{Dialect: DialectDeepSeek, APIKey: "k", Model: "deepseek-flash", ForceModel: true, Spend: NewSpendGuard(1)},
		func(_ http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			_, _ = io.ReadAll(r.Body)
			<-r.Context().Done()
		})
	c.httpClient.Transport.(*deepSeekTransport).base.(*http.Transport).ResponseHeaderTimeout = 50 * time.Millisecond

	_, err := c.Chat(context.Background(), userRequest("hi"))

	require.ErrorIs(t, err, ErrPaidUnanswered)
	assert.EqualValues(t, 1, calls.Load())
	assert.Positive(t, c.Spend().Spent())
}

func TestNewDeepSeekClientDefaultsToTheCheapModel(t *testing.T) {
	c := NewDeepSeekClient("k", "", 1)
	assert.Equal(t, DefaultDeepSeekModel, c.model)
	assert.True(t, c.forceModel)
	assert.Equal(t, DeepSeekBaseURL, c.baseURL)

	assert.Equal(t, "deepseek-v4-pro", NewDeepSeekClient("k", "deepseek-v4-pro", 1).model)
}

func TestCountPaidTokensTakesTheLastUsageOfTheText(t *testing.T) {
	before := counter(t, metrics.PaidLLMTokens.WithLabelValues("test-provider", "output"))

	countPaidTokens("test-provider", []byte(strings.Repeat("x", 100)+`"completion_tokens": 7, "completion_tokens": 9`))

	assert.EqualValues(t, 9, counter(t, metrics.PaidLLMTokens.WithLabelValues("test-provider", "output"))-before)
}

// Kept for the tests only (the server does not call it).
// NewDeepSeekClient returns a client of the DeepSeek API for the model (empty: the cheap
// one). The key is sent only in the Authorization header and is never logged.
//
// dailyUSD is the most the client may cost in a day (at the peak prices); at it the client
// refuses requests with ErrSpendCap. The guard is client.Spend().
func NewDeepSeekClient(apiKey, model string, dailyUSD float64) *LemonadeClient {
	return NewLemonadeClientWithOptions(deepSeekOptions(apiKey, model, NewSpendGuard(dailyUSD)))
}
