package domain

// NamedErrors are the errors a client may need to tell from any other. Only
// an error's words cross a connection otherwise, so these are named again on
// the far side, where errors.Is finds them as it does here.
func NamedErrors() []error {
	return []error{
		ErrUnknownSession,
		ErrSessionExists,
		ErrInvalidName,
		ErrUnknownClient,
		ErrUnknownWindow,
		ErrSessionEnding,
		ErrAgentBlocked,
		ErrAgentQuiet,
		ErrOnlyUser,
		ErrQuestionGone,
		ErrJobDropped,
		ErrTaskDropped,
		ErrNoJob,
		ErrOtherSession,
		ErrPaneGone,
		ErrSearchReplaced,
		ErrLineBefore,
	}
}
