package agentscreen

import (
	"regexp"

	"github.com/thomassbooth/floe/internal/domain"
)

// conversationID leaves out all that a shell gives a meaning, and what an agent
// would take for an option.
var conversationID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// ResumeCommand is the line that, typed into a shell, brings back a
// conversation, if floe knows how to for its kind of agent and the ID is safe
// to type.
func ResumeCommand(c domain.Conversation) (string, bool) {
	command := agents[c.Kind].resume
	if command == "" || !conversationID.MatchString(c.ID) {
		return "", false
	}
	return command + c.ID, true
}
