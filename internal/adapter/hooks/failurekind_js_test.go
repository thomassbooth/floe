package hooks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/observe"
	"github.com/thomassbooth/floe/internal/observed"
)

// failing is an error as an agent has it, and what floe is to make of it.
type failing struct {
	name, error string
	want        agent.FailureKind
	// resets is when, or how long from now if it is not a moment.
	resets time.Time
	after  time.Duration
}

// checkFailures has the lines a plugin wrote end a turn for each of the failures.
func checkFailures(t *testing.T, lines string, tests []failing) {
	t.Helper()
	var ends []observed.TurnEnded
	for line := range strings.Lines(lines) {
		ev, err := observe.Read([]byte(line), "")
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		for _, o := range ev.Observations {
			if end, ok := o.What.(observed.TurnEnded); ok {
				ends = append(ends, end)
			}
		}
	}
	if len(ends) != len(tests) {
		t.Fatalf("%d turns ended, want %d:\n%s", len(ends), len(tests), lines)
	}
	for i, tt := range tests {
		got := ends[i]
		if got.How != agent.Failed || got.Kind != tt.want {
			t.Errorf("%s: %+v, want kind %v", tt.name, got, tt.want)
		}
		switch {
		case tt.after != 0:
			if left := time.Until(got.Resets); left > tt.after || left < tt.after-time.Minute {
				t.Errorf("%s: resets in %v, want %v", tt.name, left, tt.after)
			}
		case !got.Resets.Equal(tt.resets):
			t.Errorf("%s: resets %v, want %v", tt.name, got.Resets, tt.resets)
		}
	}
}

func writeLines(t *testing.T, lines []string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "script.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func text(message string) string {
	data, _ := json.Marshal(map[string]string{"errorMessage": message})
	return string(data)
}

func TestTheKindsOfFailureOfPiAndOMP(t *testing.T) {
	t.Parallel()
	tomorrow := time.Now().Add(24 * time.Hour).UTC()
	for _, tt := range []struct {
		h      Harness
		start  string
		settle string
		tests  []failing
	}{
		{piHarness, `{"on":"session_start","event":{}}`, `{"on":"agent_settled","event":{}}`, []failing{
			{name: "overloaded", error: text(`529 {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`), want: agent.Passing},
			{name: "overloaded in the stream", error: text(`{"type":"error","error":{"type":"overloaded_error"}}`), want: agent.Passing},
			{name: "a server's error", error: text("OpenAI API error (503): busy"), want: agent.Passing},
			{name: "no network", error: text("Connection error: getaddrinfo ENOTFOUND api.example.com"), want: agent.Passing},
			{name: "a plan", error: text("You have hit your ChatGPT usage limit (plus plan). Try again in ~158 min."), want: agent.Limited, after: 158 * time.Minute},
			{name: "any 429 of ChatGPT's", error: text("You have hit your ChatGPT usage limit.")},
			{name: "a code of a plan", error: text(`429: {"error":{"type":"GoUsageLimitError"}}`), want: agent.Limited},
			{name: "no money", error: text(`429: {"error":{"code":"insufficient_quota"}}`), want: agent.NeedsPerson},
			{name: "signed out", error: text(`401 {"type":"error","error":{"type":"authentication_error"}}`), want: agent.NeedsPerson},
			{name: "no key", error: text("No API key for provider: anthropic"), want: agent.NeedsPerson},
			{name: "some 429", error: text(`429 {"type":"error","error":{"type":"rate_limit_error"}}`)},
			{name: "a bad request that speaks of 503", error: text("400: max_tokens is over 503")},
			{name: "nothing", error: `{}`},
		}},
		{ompHarness, `{"on":"session_start","agent":{"kind":"main","id":"Main","name":"main","depth":0},"event":{}}`, "", []failing{
			{name: "transient", error: `{"errorId":135168,"errorStatus":529}`, want: agent.Passing},
			{name: "timeout", error: `{"errorId":266240}`, want: agent.Passing},
			{name: "one not to be tried again", error: `{"errorId":136192,"errorStatus":503}`},
			{name: "some 429", error: `{"errorId":135168,"errorStatus":429}`},
			{name: "some 429 without a status", error: `{"errorId":135168,"errorMessage":"Too many requests"}`},
			{name: "a time beyond all limits", error: `{"errorId":528384,"errorMessage":"Limit reached retry-after-ms=999999999999999"}`},
			{name: "a plan", error: `{"errorId":528384,"errorStatus":429,"errorMessage":"Limit reached retry-after-ms=3600000"}`, want: agent.Limited, after: time.Hour},
			{name: "a plan of Codex", error: `{"errorId":528384,"errorMessage":"Limit reached retry-after=` + tomorrow.Format(time.RFC3339) + `"}`, want: agent.Limited, after: 24 * time.Hour},
			{name: "a plan that may be tried again", error: `{"errorId":659456,"errorStatus":429,"errorMessage":"Limit"}`},
			{name: "credits", error: `{"errorId":528384,"errorStatus":402}`, want: agent.NeedsPerson},
			{name: "signed out", error: `{"errorId":16781312,"errorStatus":401}`, want: agent.NeedsPerson},
			{name: "too long, though transient", error: `{"errorId":8523776}`},
			{name: "too large, the highest flag", error: `{"errorId":2147618816}`},
			{name: "of the loop itself", error: `{"errorId":135168,"errorFromAgentLoop":true}`},
			{name: "a status alone", error: `{"errorId":503}`},
			{name: "nothing", error: `{}`},
		}},
	} {
		t.Run(tt.h.Name, func(t *testing.T) {
			lines := []string{tt.start}
			for _, f := range tt.tests {
				lines = append(lines, `{"on":"agent_start","event":{}}`,
					fmt.Sprintf(`{"on":"agent_end","event":{"messages":[{"role":"assistant","content":[],"stopReason":"error",%s]}}`, f.error[1:]))
				if f.error == "{}" {
					lines[len(lines)-1] = `{"on":"agent_end","event":{"messages":[{"role":"assistant","stopReason":"error"}]}}`
				}
				if tt.settle != "" {
					lines = append(lines, tt.settle)
				}
			}
			checkFailures(t, extensionSays(t, tt.h, writeLines(t, lines)), tt.tests)
		})
	}
}

func apiError(status int, body, more string) string {
	data, _ := json.Marshal(body)
	out := `{"name":"APIError","data":{"message":"no","isRetryable":true`
	if status != 0 {
		out += fmt.Sprintf(`,"statusCode":%d`, status)
	}
	return out + `,"responseBody":` + string(data) + more + `}}`
}

func TestTheKindsOfFailureOfOpenCode(t *testing.T) {
	t.Parallel()
	const s = `"sessionID":"ses_a"`
	soon := time.Now().Add(3 * time.Hour).Truncate(time.Second)
	one := []failing{
		{name: "a server's error", error: apiError(503, "busy", ""), want: agent.Passing},
		{name: "a lost connection", error: apiError(0, "", `,"metadata":{"code":"ECONNRESET"}`), want: agent.Passing},
		{name: "overloaded in the stream", error: apiError(0, `{"error":{"code":"server_is_overloaded"}}`, ""), want: agent.Passing},
		{name: "a plan", error: apiError(429, `{"error":{"type":"usage_limit_reached","resets_at":`+strconv.FormatInt(soon.Unix(), 10)+`}}`, ""), want: agent.Limited, resets: soon},
		{name: "a time in the wrong unit", error: apiError(429, `{"error":{"type":"usage_limit_reached","resets_at":2085384600000}}`, ""), want: agent.Limited},
		{name: "a free plan", error: apiError(429, `{"error":{"type":"FreeUsageLimitError"}}`, ""), want: agent.Limited},
		{name: "no money", error: apiError(429, `{"error":{"code":"insufficient_quota"}}`, ""), want: agent.NeedsPerson},
		{name: "signed out", error: apiError(401, "", ""), want: agent.NeedsPerson},
		{name: "signed out before it asked", error: `{"name":"ProviderAuthError","data":{"message":"no"}}`, want: agent.NeedsPerson},
		{name: "some 429 that it would try again", error: apiError(429, "slow down", "")},
		{name: "one that it would try again, without a status", error: apiError(0, "", "")},
		{name: "refused", error: apiError(400, "", "")},
		{name: "too long", error: `{"name":"ContextOverflowError","data":{"message":"no"}}`},
		{name: "no data", error: `{"name":"APIError"}`},
	}
	lines := []string{`{"type":"session.created","properties":{` + s + `,"info":{"id":"ses_a","directory":"/","title":"New"}}}`, `{"prompt":"ses_a"}`}
	for _, f := range one {
		lines = append(lines, `{"type":"session.status","properties":{`+s+`,"status":{"type":"busy"}}}`,
			`{"type":"session.error","properties":{`+s+`,"error":`+f.error+`}}`,
			`{"type":"session.status","properties":{`+s+`,"status":{"type":"idle"}}}`)
	}
	script := writeLines(t, lines)
	for _, h := range []Harness{opencodeHarness, kiloHarness} {
		t.Run(h.Name+" 1", func(t *testing.T) {
			checkFailures(t, string(hosted{harness: h, side: "server", recording: script}.run(t)), one)
		})
	}

	two := []failing{
		{name: "a server's error", error: `{"type":"provider.internal","status":503}`, want: agent.Passing},
		{name: "overloaded in the stream", error: `{"type":"provider.internal","message":"Overloaded"}`, want: agent.Passing},
		{name: "a quota in the stream", error: `{"type":"provider.internal","message":"RESOURCE_EXHAUSTED"}`},
		{name: "a conflict", error: `{"type":"provider.internal","status":409}`},
		{name: "no network", error: `{"type":"provider.transport"}`, want: agent.Passing},
		{name: "a plan", error: `{"type":"provider.chatgpt-limit","retryAfterMs":3600000}`, want: agent.Limited, after: time.Hour},
		{name: "a plan without a time", error: `{"type":"provider.free-limit"}`, want: agent.Limited},
		{name: "a quota that comes back", error: `{"type":"provider.quota","retryAfterMs":3600000}`, want: agent.Limited, after: time.Hour},
		{name: "some quota", error: `{"type":"provider.quota","status":429}`},
		{name: "signed out", error: `{"type":"provider.auth","status":401}`, want: agent.NeedsPerson},
		{name: "a rate limit, or a plan's", error: `{"type":"provider.rate-limit","retryAfterMs":3600000}`},
		{name: "one yet to be invented", error: `{"type":"provider.new"}`},
		{name: "a name of every object", error: `{"type":"constructor"}`},
	}
	lines = []string{`{"type":"session.created","data":{` + s + `,"agent":"build","location":{"directory":"/"}}}`, `{"route":{"type":"session",` + s + `}}`}
	for _, f := range two {
		lines = append(lines, `{"type":"session.execution.started","data":{`+s+`}}`, `{"type":"session.execution.failed","data":{`+s+`,"error":`+f.error+`}}`)
	}
	t.Run("opencode 2", func(t *testing.T) {
		checkFailures(t, string(hosted{harness: opencodeHarness, side: "tui", recording: writeLines(t, lines)}.run(t)), two)
	})
}
