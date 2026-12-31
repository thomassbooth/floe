package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/thomassbooth/floe/internal/drive"
	"github.com/thomassbooth/floe/internal/script"
)

// step is one thing a user does, or waits for.
type step struct {
	name string
	do   func(*drive.Terminal) error
}

// parseSteps reads every step before any is done, so a mistake shows at once.
func parseSteps(args []string) ([]step, error) {
	var steps []step
	for _, arg := range args {
		do, err := parseStep(arg)
		if err != nil {
			return nil, err
		}
		steps = append(steps, step{arg, do})
	}
	return steps, nil
}

func parseStep(arg string) (func(*drive.Terminal) error, error) {
	kind, rest, _ := strings.Cut(arg, ":")
	switch kind {
	case "click":
		x, y, ok := numbers(rest, ",")
		if !ok {
			return nil, fmt.Errorf("%q: give a column and a row, as in click:10,5", arg)
		}
		return func(t *drive.Terminal) error { return t.Click(x, y) }, nil
	case "resize":
		var to size
		if err := to.Set(rest); err != nil {
			return nil, fmt.Errorf("%q: %w", arg, err)
		}
		return func(t *drive.Terminal) error { return t.Resize(to.w, to.h) }, nil
	case "wait":
		if rest == "" {
			return nil, fmt.Errorf("%q: give the text to wait for", arg)
		}
		return func(t *drive.Terminal) error {
			if _, came := t.WaitUntil(waitLimit, func(s string) bool { return strings.Contains(s, rest) }); !came {
				return fmt.Errorf("not on the screen after %v", waitLimit)
			}
			return nil
		}, nil
	}
	literal := kind == "text" && rest != ""
	if literal {
		arg = rest
	}
	keys, err := script.ParseKeys([]string{arg}, literal)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		if err := drive.CheckKey(k); err != nil {
			return nil, err
		}
	}
	return func(t *drive.Terminal) error {
		for _, k := range keys {
			t.Press(k)
		}
		return nil
	}, nil
}

// size is that of a terminal, as a flag and in a step.
type size struct{ w, h int }

func (s *size) String() string { return fmt.Sprintf("%dx%d", s.w, s.h) }

func (s *size) Set(text string) error {
	w, h, ok := numbers(text, "x")
	if !ok || w < 1 || h < 1 || w > 1000 || h > 1000 {
		return fmt.Errorf("give columns and rows from 1 to 1000, as in 80x24")
	}
	*s = size{w, h}
	return nil
}

func numbers(text, between string) (a, b int, ok bool) {
	first, second, _ := strings.Cut(text, between)
	a, errA := strconv.Atoi(first)
	b, errB := strconv.Atoi(second)
	return a, b, errA == nil && errB == nil && a >= 0 && b >= 0
}
