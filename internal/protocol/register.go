package protocol

import (
	"encoding/gob"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// Every concrete type that travels inside an interface must be registered
// with gob. The tests check these lists against the domain and
// lifecycle packages.
var (
	messages = []Message{
		Hello{}, Welcome{}, Ping{}, Pong{}, Apply{}, CommandRequest{}, CommandReply{},
		Event{}, ScreenUpdate{}, Seen{},
		GridRequest{}, GridReply{}, StateRequest{}, StateReply{},
		CanRecord{}, RecordRequest{}, RecordReply{}, Record{}, Recorded{},
	}
	commands = []domain.Command{
		domain.IdentifyClient{}, domain.SetArea{}, domain.AttachSession{}, domain.CreateSession{},
		domain.SwitchSession{}, domain.CycleSession{}, domain.RenameSession{}, domain.MoveSession{},
		domain.KillSession{},
		domain.NewWindow{}, domain.SplitWindow{}, domain.FocusDirection{},
		domain.FocusWindow{}, domain.ResizeWindow{}, domain.MoveWindow{},
		domain.CycleFocus{}, domain.PlaceWindow{}, domain.ResizeWindowEdge{},
		domain.ToggleMaximize{}, domain.SnapWindow{}, domain.Tidy{},
		domain.CloseWindow{}, domain.SendKey{}, domain.SendMouse{},
		domain.Paste{}, domain.MinimizeWindow{}, domain.RestoreMinimized{},
		domain.TogglePin{}, domain.RenameWindow{}, domain.Scripted{},
		domain.ObserveAgent{}, domain.DescribeAgent{}, domain.ListWindows{}, domain.ListSessions{},
		domain.CreateWindow{}, domain.SendKeys{}, domain.RunCommand{},
		domain.PromptAgent{}, domain.FollowSteps{}, domain.Watch{}, domain.AnswerAgent{}, domain.AnswerPassed{}, domain.FocusAgent{}, domain.ShowWindow{},
		domain.TerminalFocus{}, domain.PastAgents{},
	}
	events = []domain.Event{
		domain.LayoutChanged{}, domain.SessionsChanged{}, domain.ClipboardSet{},
		domain.CommandFailed{}, domain.Detached{}, domain.AgentsChanged{},
		domain.AgentNeedsYou{}, domain.AgentStep{}, domain.PromptFollowed{},
		domain.CameBack{}, domain.PassAnswer{},
	}
	claims = []lifecycle.Claim{
		lifecycle.Began{}, lifecycle.Ended{}, lifecycle.PromptTaken{}, lifecycle.Prompted{}, lifecycle.TurnEnded{},
		lifecycle.ToolBegan{}, lifecycle.ToolEnded{}, lifecycle.Asked{}, lifecycle.StillWaits{},
		lifecycle.Settled{}, lifecycle.ChildAnnounced{}, lifecycle.ChildDescribed{}, lifecycle.ChildrenLeft{},
		lifecycle.NobodyWaits{}, lifecycle.NowIs{},
	}
)

func init() {
	for _, m := range messages {
		gob.Register(m)
	}
	for _, c := range commands {
		gob.Register(c)
	}
	for _, e := range events {
		gob.Register(e)
	}
	for _, c := range claims {
		gob.Register(c)
	}
	gob.Register(Error{})
}
