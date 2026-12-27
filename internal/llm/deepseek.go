package llm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptrace"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go-monolith/metrics"
)

// DeepSeek as the model of a purpose (so far the Oracle; ORACLE_LLM=deepseek). The API is
// OpenAI compatible, but a few things of the local server's dialect are not understood and a
// few of its own matter, found by measuring it on 2026-11-14:
//
//   - thinking is ON by default, and with tools in the request the next request must carry
//     reasoning_content or it is a 400, which this application does not keep - so the request
//     says {"thinking": {"type": "disabled"}} (and it is cheaper: no hidden output tokens);
//   - chat_template_kwargs and top_k are only for llama-server and are left out;
//   - the strict json_schema output of the local server is asked as json_object (the prompt
//     of the caller must name the JSON it wants, as the Oracle's does);
//   - the reply of the API tells how many input tokens came from its cache, which is what
//     the money is counted from (paid_llm_tokens_total).
const (
	// DeepSeekBaseURL is the API of DeepSeek.
	DeepSeekBaseURL = "https://api.deepseek.com"
	// DefaultDeepSeekModel is the cheap model; the other one is deepseek-v4-pro.
	DefaultDeepSeekModel = "deepseek-flash"

	// deepSeekProvider is the label of the metrics.
	deepSeekProvider = "deepseek"

	// usageTail is how much of the end of a reply is kept to read the usage from: in a
	// stream it is in the last chunk, in a plain reply after the choices.
	usageTail = 16 << 10
)

// Dialect says which server is behind the client.
type Dialect int

const (
	// DialectLocal is llama-server behind Lemonade: the request goes out as the caller built it.
	DialectLocal Dialect = iota
	// DialectDeepSeek is the paid API of DeepSeek.
	DialectDeepSeek
)

// deepSeekOptions are the options of a client of DeepSeek; the guard may be shared with
// other clients of the same account (see Paid).
func deepSeekOptions(apiKey, model string, guard *SpendGuard) Options {
	if model == "" {
		model = DefaultDeepSeekModel
	}
	return Options{
		BaseURL:    DeepSeekBaseURL,
		Model:      model,
		ForceModel: true, // a name chosen elsewhere is a model of the local server
		APIKey:     apiKey,
		Dialect:    DialectDeepSeek,
		Spend:      guard,
		// A cloud API runs many requests at once; the slots only keep this process modest.
		Slots:           8,
		BackgroundSlots: 2,
	}
}

// deepSeekRequestBody turns a request built for the local server into one DeepSeek accepts.
func deepSeekRequestBody(raw []byte) ([]byte, error) {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	delete(body, "chat_template_kwargs")
	delete(body, "top_k")
	body["thinking"] = map[string]any{"type": "disabled"}
	if format, ok := body["response_format"].(map[string]any); ok && format["type"] == "json_schema" {
		body["response_format"] = map[string]any{"type": "json_object"}
	}
	return json.Marshal(body)
}

// ErrPaidUnanswered: the paid provider has the request and has not begun its reply in time. It may bill it all
// the same, so it is not sent again by itself (retryable): that was paid up to three times, and the first ones
// were not in the limit of the day (2026-12-27).
var ErrPaidUnanswered = errors.New("the paid model did not answer in time")

// deepSeekTransport rewrites the chat requests to the dialect of DeepSeek and counts the
// tokens of the replies.
type deepSeekTransport struct {
	base  http.RoundTripper
	spend *SpendGuard
}

func newDeepSeekTransport(spend *SpendGuard) *deepSeekTransport {
	base := http.DefaultTransport.(*http.Transport).Clone()
	// A reply that has not begun in a minute is not coming; a stream may then run as long as it likes.
	base.ResponseHeaderTimeout = time.Minute
	return &deepSeekTransport{base: base, spend: spend}
}

// RoundTrip sends a request to DeepSeek in the form it takes, only while the daily limit allows it, and notes
// what it cost.
func (t *deepSeekTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	model := ""
	if req.Body != nil && req.Method == http.MethodPost {
		// The limit is checked before anything is sent: the request that would cross it is not made.
		if t.spend != nil {
			if err := t.spend.Allow(); err != nil {
				_ = req.Body.Close()
				return nil, err
			}
		}
		raw, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
		body, err := deepSeekRequestBody(raw)
		if err != nil {
			return nil, err
		}
		model = requestModel(body)
		req = req.Clone(req.Context())
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
		req.ContentLength = int64(len(body))
	}

	sent := 0
	if req.Body != nil {
		sent = int(req.ContentLength)
	}
	var arrived atomic.Bool // the whole request was sent
	if sent > 0 {
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
			WroteRequest: func(info httptrace.WroteRequestInfo) { arrived.Store(info.Err == nil) },
		}))
	}
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		metrics.PaidLLMRequests.WithLabelValues(deepSeekProvider, "network_error").Inc()
		// A request given up by its caller (a stop, a timeout) or by us (no reply in a minute) may already be
		// at the provider, which goes on and bills it; one that never left (no network) costs nothing.
		var late net.Error
		unanswered := arrived.Load() && errors.As(err, &late) && late.Timeout()
		if sent > 0 && (unanswered || req.Context().Err() != nil) {
			t.spend.addEstimated(model, sent, 0, false)
		}
		if unanswered {
			err = fmt.Errorf("%w: %w", ErrPaidUnanswered, err)
		}
		return resp, err
	}
	metrics.PaidLLMRequests.WithLabelValues(deepSeekProvider, statusClass(resp.StatusCode)).Inc()
	resp.Body = &usageBody{
		rc: resp.Body, model: model, spend: t.spend,
		sent: sent, ok: resp.StatusCode/100 == 2,
		stream: strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream"),
	}
	return resp, nil
}

// requestModel is the model named in a request body ("" if it names none).
func requestModel(body []byte) string {
	var named struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(body, &named)
	return named.Model
}

func statusClass(code int) string {
	return strconv.Itoa(code/100) + "xx"
}

// usageBody passes the reply on and, when it is closed, counts the tokens it reports. A
// reply that ends without its usage (a stream stopped by the caller or cut by the network)
// was still billed, so its cost is estimated from the bytes that went out and came in.
type usageBody struct {
	rc     io.ReadCloser
	model  string
	spend  *SpendGuard
	sent   int  // bytes of the request body
	ok     bool // a 2xx answer: an error answer costs nothing
	stream bool // text/event-stream: one event per piece of the answer
	tail   []byte
	read   int // bytes of the reply read so far
	lines  int // line ends of the reply read so far
	once   sync.Once
}

func (b *usageBody) Read(p []byte) (int, error) {
	n, err := b.rc.Read(p)
	if n > 0 {
		b.read += n
		b.lines += bytes.Count(p[:n], []byte{'\n'})
		b.tail = append(b.tail, p[:n]...)
		if len(b.tail) > usageTail {
			b.tail = b.tail[len(b.tail)-usageTail:]
		}
	}
	return n, err
}

func (b *usageBody) Close() error {
	b.once.Do(func() {
		if b.ok && b.sent > 0 && !usageOutput.Match(b.tail) {
			b.spend.addEstimated(b.model, b.sent, b.answerTokens(), true)
			return
		}
		hit, miss, out := countPaidTokens(deepSeekProvider, b.tail)
		if b.spend != nil {
			b.spend.Add(EstimateCost(b.model, hit, miss, out))
		}
	})
	return b.rc.Close()
}

// answerTokens is an upper bound of the tokens of an answer read without its usage: in a
// stream every event (a "data:" line and an empty one) carries a piece of about one token,
// otherwise the JSON is mostly the text itself.
func (b *usageBody) answerTokens() int {
	if b.stream {
		return (b.lines / 2) * estimatedTokensPerEvent
	}
	return ceilDiv(b.read, estimatedBytesPerToken)
}

const (
	// estimatedBytesPerToken is fewer bytes than a token takes (about 4 in English, 5-6
	// in Bulgarian, where a letter is 2 bytes), so a count from it is too high, not too low.
	estimatedBytesPerToken = 3
	// estimatedTokensPerEvent is more than the one token a streamed event usually holds.
	estimatedTokensPerEvent = 2
)

func ceilDiv(a, b int) int { return (a + b - 1) / b }

// addEstimated counts a reply whose usage is not known: the whole request as input that
// was not in the cache (the dearer price) and the answer as far as it came. The tokens go
// to their own kinds of paid_llm_tokens_total, apart from the ones the provider reported.
func (g *SpendGuard) addEstimated(model string, sentBytes, answerTokens int, replied bool) {
	in := float64(ceilDiv(sentBytes, estimatedBytesPerToken))
	out := float64(answerTokens)
	metrics.PaidLLMTokens.WithLabelValues(deepSeekProvider, "cache_miss_estimated").Add(in)
	if out > 0 {
		metrics.PaidLLMTokens.WithLabelValues(deepSeekProvider, "output_estimated").Add(out)
	}
	usd := EstimateCost(model, 0, in, out)
	slog.Info("a paid reply came without its usage; its cost is estimated",
		slog.Bool("replied", replied), slog.Float64("input_tokens", in), slog.Float64("output_tokens", out), slog.Float64("usd", usd))
	if g != nil {
		g.Add(usd)
	}
}

var (
	usageHit    = regexp.MustCompile(`"prompt_cache_hit_tokens"\s*:\s*(\d+)`)
	usageMiss   = regexp.MustCompile(`"prompt_cache_miss_tokens"\s*:\s*(\d+)`)
	usageOutput = regexp.MustCompile(`"completion_tokens"\s*:\s*(\d+)`)
)

// lastNumber is the last value of the field in the text (0 when it is not there).
func lastNumber(re *regexp.Regexp, text []byte) float64 {
	all := re.FindAllSubmatch(text, -1)
	if len(all) == 0 {
		return 0
	}
	n, _ := strconv.ParseFloat(string(all[len(all)-1][1]), 64)
	return n
}

// countPaidTokens adds what a reply says it used to the counters and returns it. The
// counters are the base of the money (see "The Oracle on DeepSeek" in the README); the
// guard prices the same numbers for its daily limit.
func countPaidTokens(provider string, reply []byte) (hit, miss, out float64) {
	hit, miss, out = lastNumber(usageHit, reply), lastNumber(usageMiss, reply), lastNumber(usageOutput, reply)
	for kind, n := range map[string]float64{"cache_hit": hit, "cache_miss": miss, "output": out} {
		if n > 0 {
			metrics.PaidLLMTokens.WithLabelValues(provider, kind).Add(n)
		}
	}
	return hit, miss, out
}
