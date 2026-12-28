package hooks

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/observed"
)

func TestTheKindsOfFailureThatHooksTell(t *testing.T) {
	t.Parallel()
	type fields map[string]string
	claude := func(code, text string) fields {
		return fields{"hook_event_name": "StopFailure", "session_id": "s1", "error": code, "last_assistant_message": text}
	}
	coded := func(code, details string) fields {
		return fields{"hook_event_name": "StopFailure", "session_id": "s1", "error": code, "error_details": details}
	}
	grok := func(code, details string) fields {
		return fields{"hook_event_name": "StopFailure", "sessionId": "s1", "error": code, "errorDetails": details}
	}
	kimi := func(name, message string) fields {
		return fields{"hook_event_name": "StopFailure", "session_id": "s1", "agent_id": "main", "error_type": name, "error_message": message}
	}
	maki := func(text string) fields { return fields{"event": "TurnError", "session_id": "s1", "text": text} }

	read := make(map[string]func([]byte) (Report, error))
	for _, h := range Harnesses() {
		read[h.Name] = h.Read
	}

	for _, tt := range []struct {
		harness string
		in      fields
		want    agent.FailureKind
	}{
		// As in transcripts of 2.1.355.
		{"claude", claude("rate_limit", "You've hit your 5-hour limit · resets 12:40am (Asia/Dubai)"), agent.Limited},
		{"claude", claude("server_error", "API Error: Connection lost mid-response. The response above may be incomplete."), agent.Passing},
		{"claude", claude("authentication_failed", "Login expired · Please run /login"), agent.NeedsPerson},
		{"claude", claude("rate_limit", "API Error: Server is temporarily limiting requests (not your usage limit) · Rate limited"), agent.Passing},
		{"claude", claude("rate_limit", "You've hit your monthly spend limit · raise it at claude.ai"), agent.FailureUnknown},
		{"claude", claude("rate_limit", "You've hit your limit · resets 3pm (Asia/Dubai)"), agent.Limited},
		{"claude", claude("rate_limit", "API Error: Request rejected (429)"), agent.FailureUnknown},
		{"claude", claude("rate_limit", ""), agent.FailureUnknown},
		{"claude", claude("billing_error", "Credit balance is too low"), agent.NeedsPerson},
		{"claude", claude("invalid_request", "Prompt is too long"), agent.FailureUnknown},
		{"claude", claude("max_output_tokens", ""), agent.FailureUnknown},
		{"claude", claude("unknown", "Request timed out"), agent.FailureUnknown},
		{"claude", claude("something_new", ""), agent.FailureUnknown},

		{"qwen", coded("server_error", "503 Overloaded"), agent.Passing},
		{"qwen", coded("server_error", "503 auth_unavailable: no auth available"), agent.FailureUnknown},
		{"qwen", coded("rate_limit", "429 Throttling.AllocationQuota"), agent.FailureUnknown},
		{"qwen", coded("authentication_failed", "401"), agent.NeedsPerson},
		{"qwen", coded("billing_error", "Quota exhausted: The quota will reset at 07-27 09:25:00 UTC."), agent.Limited},
		{"qwen", coded("billing_error", "402 You've used up your weekly credits. Your credits are expected to reset in 2 days and 3 hours."), agent.Limited},
		{"qwen", coded("billing_error", "402 Payment required"), agent.NeedsPerson},
		{"qwen", coded("billing_error", "Your quota is not enough"), agent.FailureUnknown},
		{"qwen", coded("loop_detected", ""), agent.FailureUnknown},

		{"qoder", coded("overloaded", "chat: HTTP 529: busy"), agent.Passing},
		{"qoder", coded("server_error", "chat: HTTP 502: bad gateway"), agent.Passing},
		{"qoder", coded("rate_limit", "chat: HTTP 429: {}"), agent.FailureUnknown},
		{"qoder", coded("authentication_failed", "chat: HTTP 401: {}"), agent.NeedsPerson},
		{"qoder", coded("authentication_failed", `chat: HTTP 403: {"code":"112"}`), agent.FailureUnknown},
		{"qoder", coded("billing_error", "chat: HTTP 402: {}"), agent.NeedsPerson},
		{"qoder", coded("empty_response", ""), agent.FailureUnknown},

		{"grok", grok("rate_limit", "API error (status 503 Service Unavailable): busy"), agent.Passing},
		{"grok", grok("rate_limit", "API error (status 429 Too Many Requests): slow down"), agent.FailureUnknown},
		{"grok", grok("rate_limit", "API error (status 429 Too Many Requests): [WKE=subscription:free-usage-exhausted]"), agent.Limited},
		{"grok", grok("rate_limit", "API error (status 429 Too Many Requests): You ran out of credits. [WKE=personal-team-blocked:spending-limit]"), agent.NeedsPerson},
		{"grok", grok("invalid_request", "API error (status 402 Payment Required): no"), agent.NeedsPerson},
		{"grok", grok("invalid_request", "API error (status 403 Forbidden): no"), agent.FailureUnknown},
		{"grok", grok("server_error", "API error (status 502 Bad Gateway): no"), agent.Passing},
		{"grok", grok("server_error", "Unauthorized (401): sign in"), agent.NeedsPerson},
		{"grok", grok("server_error", "No space left on device"), agent.FailureUnknown},
		{"grok", grok("authentication_failed", ""), agent.NeedsPerson},

		{"kimi", kimi("APIProviderOverloadedError", "busy"), agent.Passing},
		{"kimi", kimi("APIConnectionError", "Connection error."), agent.Passing},
		{"kimi", kimi("APIProviderRateLimitError", "429 You've reached your 5-hour usage limit. Your quota will reset when the current 5-hour window ends."), agent.Limited},
		{"kimi", kimi("APIProviderQuotaExhaustedError", "You've reached your weekly (7-day) usage limit."), agent.Limited},
		{"kimi", kimi("APIProviderRateLimitError", "Your credit balance is insufficient."), agent.NeedsPerson},
		{"kimi", kimi("APIProviderRateLimitError", "Your account is suspended due to insufficient balance"), agent.FailureUnknown},
		{"kimi", kimi("APIProviderRateLimitError", "We're receiving too many requests at the moment. Please wait a moment and try again."), agent.Passing},
		{"kimi", kimi("APIStatusError", "HTTP 502 Bad Gateway"), agent.Passing},
		{"kimi", kimi("APIStatusError", "HTTP 400 Bad Request"), agent.FailureUnknown},
		{"kimi", kimi("Error2", `OAuth provider "kimi" requires login before it can be used.`), agent.NeedsPerson},
		{"kimi", kimi("TypeError", "terminated"), agent.FailureUnknown},

		{"maki", maki("provider is overloaded, try again later"), agent.Passing},
		{"maki", maki("server error (503)"), agent.Passing},
		{"maki", maki("server error (500)"), agent.FailureUnknown},
		{"maki", maki("rate limited, try again in a moment"), agent.FailureUnknown},
		{"maki", maki("authentication failed, run `maki auth login` or check your API key"), agent.NeedsPerson},
		{"maki", maki("API error (402): pay"), agent.NeedsPerson},
		{"maki", maki("API error (503): do not try again"), agent.FailureUnknown},
	} {
		data, err := json.Marshal(tt.in)
		if err != nil {
			t.Fatal(err)
		}
		r, err := read[tt.harness](data)
		if err != nil || len(r.Observations) == 0 {
			t.Errorf("%s: %s: said %v, %v", tt.harness, data, r, err)
			continue
		}
		end, ok := r.Observations[0].What.(observed.TurnEnded)
		if !ok || end.How != agent.Failed || end.Kind != tt.want || end.Resets.IsZero() != (tt.want != agent.Limited || tt.harness != "claude") {
			t.Errorf("%s: %s:\ngot %+v, want kind %v", tt.harness, data, r.Observations[0].What, tt.want)
		}
	}
}

func TestWhenClaudeCodesLimitResets(t *testing.T) {
	t.Parallel()
	dubai, err := time.LoadLocation("Asia/Dubai")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2026, 12, 30, 21, 15, 0, 0, dubai)
	for text, want := range map[string]time.Time{
		"12:40am (Asia/Dubai)":             time.Date(2026, 12, 31, 0, 40, 0, 0, dubai),
		"11pm (Asia/Dubai)":                time.Date(2026, 12, 30, 23, 0, 0, 0, dubai),
		"5:30pm (UTC)":                     time.Date(2026, 12, 30, 17, 30, 0, 0, time.UTC),
		"9:12pm (Asia/Dubai)":              time.Date(2026, 12, 30, 21, 12, 0, 0, dubai),
		"Dec 31, 9am (Asia/Dubai)":         time.Date(2026, 12, 31, 9, 0, 0, 0, dubai),
		"Jan 3, 2027, 9:05am (Asia/Dubai)": time.Date(2027, 1, 3, 9, 5, 0, 0, dubai),
		"9:05pm (Asia/Dubai)":              time.Date(2026, 12, 31, 21, 5, 0, 0, dubai),
		"Mon 12:00am":                      {},
		"12:40am":                          {},
		"12:40am (Nowhere/Land)":           {},
		"25am (Asia/Dubai)":                {},
		"soon":                             {},
	} {
		if got := claudeResetsAt(text, now.UTC()); !got.Equal(want) {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}
