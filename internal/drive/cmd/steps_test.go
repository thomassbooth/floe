package main

import (
	"strings"
	"testing"
)

func TestAMistakeInAStepIsSaidBeforeAnythingRuns(t *testing.T) {
	t.Parallel()
	for arg, want := range map[string]string{
		"click:10":      "a column and a row",
		"click:-1,2":    "a column and a row",
		"resize:60":     "columns and rows",
		"resize:0x20":   "columns and rows",
		"resize:9999x9": "columns and rows",
		"wait:":         "the text to wait for",
		"ctrl+nokey":    "is not a key",
		"shift+enter":   "cannot send",
		"super+a":       "cannot send",
	} {
		if _, err := parseSteps([]string{"enter", arg}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want an error with %q", arg, err, want)
		}
	}
}
