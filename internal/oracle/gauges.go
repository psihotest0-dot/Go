package oracle

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// What the bot holds now, for "какво прави ботът?": the number of open positions, the share of the
// account in them and whether each has a stop. The bot publishes them for Prometheus on its page
// /metrics (trading_system/observability/metrics.py); the backend reads the same page. No sum of
// money and no result of a trade is read: the evaluation of the Oracle must not be looked at early.

const (
	gaugeTimeout  = 2 * time.Second
	gaugeMaxBytes = 1 << 20
	// gaugeStaleAfter: the bot's loop beats every minute or so; its own alert is at 15 minutes too
	// (AlpacaLoopStalled, AlpacaProtectionCheckStale).
	gaugeStaleAfter = 15 * time.Minute
)

// The names of the gauges the bot sets.
const (
	gaugeEquity       = "alpaca_account_equity" // only to tell "no positions" from "not read yet"
	gaugePositions    = "alpaca_active_positions"
	gaugeExposure     = "alpaca_gross_exposure"
	gaugeUnprotected  = "alpaca_unprotected_positions"
	gaugeHeartbeat    = "alpaca_heartbeat_timestamp_seconds"
	gaugeStopsChecked = "alpaca_protection_check_timestamp_seconds"
)

// GaugeSource is the /metrics page of one program of the bot.
type GaugeSource struct {
	Name string // as the program calls itself ("paper3")
	URL  string
}

// ParseGaugeSources reads BOT_METRICS: "name=http://…/metrics", more of them with commas. A part
// that is not one is an error, and the good ones are returned all the same.
func ParseGaugeSources(raw string) ([]GaugeSource, error) {
	var out []GaugeSource
	var bad error
	for i, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, address, _ := strings.Cut(part, "=")
		name, address = strings.TrimSpace(name), strings.TrimSpace(address)
		u, err := url.Parse(address)
		if err != nil || !callerPattern.MatchString(name) || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			// The number of the part, not its text: an address can carry a password.
			bad = fmt.Errorf("BOT_METRICS: part %d is not name=http://host:port/metrics", i+1)
			continue
		}
		out = append(out, GaugeSource{Name: name, URL: address})
	}
	return out, bad
}

// Positions is what one program of the bot holds.
type Positions struct {
	Open        int
	Exposure    float64 // the share of the account in positions: 0.52 = 52 %
	Unprotected int     // open positions without a stop
	Beat        time.Time
	// StopsChecked is when the stops were last looked at: Unprotected is true of that moment.
	StopsChecked time.Time
}

// PositionsState is a source and what it said, or why it said nothing.
type PositionsState struct {
	Name string
	Positions
	Err error
}

// readPositions reads the page of src.
func readPositions(ctx context.Context, client *http.Client, src GaugeSource) (Positions, error) {
	ctx, cancel := context.WithTimeout(ctx, gaugeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return Positions{}, fmt.Errorf("the metrics of %s: %w", src.Name, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return Positions{}, fmt.Errorf("the metrics of %s: %w", src.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Positions{}, fmt.Errorf("the metrics of %s: status %d", src.Name, resp.StatusCode)
	}
	values, err := parseGauges(io.LimitReader(resp.Body, gaugeMaxBytes))
	if err != nil {
		return Positions{}, fmt.Errorf("the metrics of %s: %w", src.Name, err)
	}
	for _, name := range []string{gaugeEquity, gaugePositions, gaugeExposure, gaugeUnprotected, gaugeHeartbeat, gaugeStopsChecked} {
		if v, ok := values[name]; !ok || math.IsNaN(v) || math.IsInf(v, 0) {
			return Positions{}, fmt.Errorf("the metrics of %s have no %s", src.Name, name)
		}
	}
	if values[gaugeEquity] == 0 {
		return Positions{}, fmt.Errorf("the metrics of %s: the account is not read yet", src.Name)
	}
	return Positions{
		Open:         int(values[gaugePositions]),
		Exposure:     values[gaugeExposure],
		Unprotected:  int(values[gaugeUnprotected]),
		Beat:         unixTime(values[gaugeHeartbeat]),
		StopsChecked: unixTime(values[gaugeStopsChecked]),
	}, nil
}

// parseGauges reads the text format of Prometheus: "name value" on a line. A series with labels and
// a comment are left out; nothing the backend reads has labels.
func parseGauges(r io.Reader) (map[string]float64, error) {
	out := map[string]float64{}
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") || strings.Contains(fields[0], "{") {
			continue
		}
		if v, err := strconv.ParseFloat(fields[1], 64); err == nil {
			out[fields[0]] = v
		}
	}
	return out, lines.Err()
}

// unixTime is the time of a gauge in Unix seconds; zero for one that was never set.
func unixTime(seconds float64) time.Time {
	if seconds <= 0 {
		return time.Time{}
	}
	return time.Unix(int64(seconds), 0)
}

// line says in words what the program holds.
func (p PositionsState) line(now time.Time, loc *time.Location) string {
	if p.Err != nil {
		return fmt.Sprintf("отворените позиции на %s не се прочетоха — контейнерът му върви ли?", p.Name)
	}
	var text string
	switch {
	case p.Open == 0:
		text = fmt.Sprintf("%s няма отворени позиции", p.Name)
	case p.Open == 1:
		text = fmt.Sprintf("%s държи 1 отворена позиция, %.0f %% от сметката", p.Name, p.Exposure*100)
	default:
		text = fmt.Sprintf("%s държи %d отворени позиции, общо %.0f %% от сметката", p.Name, p.Open, p.Exposure*100)
	}
	if p.Open > 0 {
		switch {
		case now.Sub(p.StopsChecked) > gaugeStaleAfter:
			text += "; дали имат стоп, не е проверявано" + sinceWord(p.StopsChecked, now, loc)
		case p.Unprotected == 0 && p.Open == 1:
			text += "; има стоп"
		case p.Unprotected == 0:
			text += "; всички имат стоп"
		case p.Unprotected == 1:
			text += "; ⚠️ 1 е без стоп"
		default:
			text += fmt.Sprintf("; ⚠️ %d са без стоп", p.Unprotected)
		}
	}
	if now.Sub(p.Beat) > gaugeStaleAfter {
		text += "; ⚠️ цикълът му не е отчитал работа" + sinceWord(p.Beat, now, loc)
	}
	return text
}

// sinceWord ends "не е …": " от 3 ч (последно в 27.12 09:00)", or that it never happened since the
// program started.
func sinceWord(t, now time.Time, loc *time.Location) string {
	if t.IsZero() {
		return ", откакто контейнерът тръгна"
	}
	return fmt.Sprintf(" от %s (последно в %s)", ago(now.Sub(t)), t.In(loc).Format("02.01 15:04"))
}
