package hooks

import (
	"cmp"
	"encoding/json"
	"fmt"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/observed"
)

func readAntigravity(data []byte) (Report, error) {
	var in AntigravityInput
	if err := json.Unmarshal(data, &in); err != nil {
		return Report{}, fmt.Errorf("read the hook's input: %w", err)
	}
	r := Report{Who: in.who(), Observations: AntigravityObservations(in)}
	if in.Root == in.Conversation {
		r.Dir = in.Dir
		if in.Event == antigravityStart && in.Root != "" {
			r.Context = antigravityNote()
		}
	}
	return r, nil
}

// antigravityNote is startNote as a step that stays in the conversation.
func antigravityNote() []byte {
	type message struct {
		Text string `json:"systemMessage"`
	}
	type step struct {
		Message message `json:"systemMessage"`
	}
	out, _ := json.Marshal(map[string][]step{"injectSteps": {{message{startNote}}}})
	return out
}

func (in AntigravityInput) who() observed.Origin {
	who := observed.Origin{Harness: harness.Antigravity, Conversation: in.Root}
	if in.Root != in.Conversation {
		who.Child = in.Conversation
	}
	return who
}

// AntigravityObservations is ClaudeObservations for Antigravity CLI. It says
// nothing for versions that do not tell a subagent's hooks from the agent's own.
func AntigravityObservations(in AntigravityInput) []observed.Observation {
	if in.Root == "" || in.Conversation == "" {
		return nil
	}
	t := told{who: in.who()}
	call := agent.ToolCallID(cmp.Or(in.Call.ID, in.Call.Name))
	switch in.Event {
	case antigravityStart:
		if t.who.Child == "" {
			t.say(observed.Began{})
		}
	case "PreInvocation":
		// It comes before each call of the model, the first of which is all there
		// is to tell that a turn starts.
		if t.who.Child != "" {
			t.sayAs(observed.Origin{Harness: t.who.Harness, Conversation: in.Root}, observed.ChildDescribed{
				Child: in.Conversation, Details: observed.Details{About: firstLine(in.LastInput), Background: true},
			})
		}
		t.say(observed.PromptTaken{})
		if t.who.Child == "" {
			sayPrompt(t.say, in.LastInput)
		}
	case "PreToolUse":
		t.say(observed.ToolBegan{Call: call, Tool: in.Call.Name})
		if in.Call.Name == "ask_question" {
			t.say(observed.Asked{Kind: agent.Input, Text: in.question(), Call: call})
		}
	case "PostToolUse":
		if in.Call.Name == "manage_subagents" && in.Error == "" {
			in.killed(&t)
		}
		t.say(observed.ToolEnded{Call: call})
	case "Stop":
		in.stopped(&t)
	}
	return t.out
}

func (in AntigravityInput) question() string {
	var args struct {
		Questions []struct {
			Question string `json:"question"`
		} `json:"questions"`
	}
	if json.Unmarshal(in.Call.Args, &args) != nil || len(args.Questions) == 0 {
		return ""
	}
	return args.Questions[0].Question
}

// killed says which subagents a call ended.
func (in AntigravityInput) killed(t *told) {
	var args struct {
		Action string
		IDs    []string `json:"ConversationIds"`
	}
	if json.Unmarshal(in.Call.Args, &args) != nil {
		return
	}
	switch args.Action {
	case "kill":
		for _, id := range args.IDs {
			who := observed.Origin{Harness: t.who.Harness, Conversation: in.Root, Child: id}
			t.sayAs(who, observed.Ended{Reason: agent.Stopped})
		}
	case "kill_all":
		t.say(observed.ChildrenLeft{})
	}
}

func (in AntigravityInput) stopped(t *told) {
	end := observed.TurnEnded{How: agent.Completed}
	switch in.Reason {
	case "ERROR":
		end = observed.TurnEnded{How: agent.Failed, Why: in.Error}
	case "USER_CANCELED":
		end.How = agent.Interrupted
	case "MAX_INVOCATIONS", "MAX_FORCED_INVOCATIONS":
		end = observed.TurnEnded{How: agent.Failed, Why: "It reached its limit of model calls"}
	case "MAX_TOKEN_BUDGET_EXCEEDED":
		end = observed.TurnEnded{How: agent.Failed, Why: "It used up its token budget"}
	case "":
		end.How = agent.EndUnknown
	default:
		end.Said = lastSaid(in.Transcript, antigravityEntry)
	}
	t.say(end)
	// A message can wake a subagent up again, which brings it back.
	if end.How == agent.Interrupted {
		t.childOver(agent.Stopped)
	} else {
		t.childOver(agent.Finished)
	}
}
