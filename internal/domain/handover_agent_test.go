package domain

import (
	"reflect"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

func TestAnAgentThatIsWrittenDownComesBackAsItWas(t *testing.T) {
	at := time.Unix(1000, 0).UTC()
	for _, from := range []heard.Sandbox{heard.Nowhere, 7} {
		says := func(s string) heard.Text { return heard.From(from, s) }
		want := Agent{
			Kind: "pi", State: AgentIdle, Failed: true, Failure: FailureLimited, Resets: at, Message: says("message"),
			Checked: true, Reviewed: true, Since: at, Unseen: true, Branch: says("branch"), Dir: says("dir"), Path: says("path"),
			About: says("about"), Prompt: says("prompt"), Question: heard.From(from, &Question{ID: "q"}), AsksLeader: true, Hushed: true,
			Subagents: []Subagent{{ID: "s", Kind: "critic", Description: says("description"), State: AgentWorking, Failed: true, Message: says("its message"), Since: at}},
		}
		requireEveryFieldSet(t, []Agent{want})
		requireEveryFieldSet(t, want.Subagents)
		if got := want.Held().Agent(); !reflect.DeepEqual(got, want) {
			t.Errorf("from %d it comes back as %+v", from, got.Held())
		}
		// Any one field is enough to say where it is from.
		if got := (Agent{Message: says("message")}).Held().Agent(); got.Message.From() != from {
			t.Errorf("from %d a message alone comes back from %d", from, got.Message.From())
		}
	}
}
