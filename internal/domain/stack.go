package domain

import "slices"

// Stack holds the windows' stacking order, back to front.
type Stack struct {
	order []WindowID
}

// NewStack returns an empty stack.
func NewStack() *Stack {
	return &Stack{}
}

// Len returns the number of windows.
func (s *Stack) Len() int { return len(s.order) }

// Add puts a window on top of the stack.
func (s *Stack) Add(id WindowID) {
	if !slices.Contains(s.order, id) {
		s.order = append(s.order, id)
	}
}

// Remove takes a window out and reports whether it was there.
func (s *Stack) Remove(id WindowID) bool {
	i := slices.Index(s.order, id)
	if i < 0 {
		return false
	}
	s.order = slices.Delete(s.order, i, i+1)
	return true
}

// Raise moves a window to the top and reports whether the order changed.
func (s *Stack) Raise(id WindowID) bool {
	i := slices.Index(s.order, id)
	if i < 0 || i == len(s.order)-1 {
		return false
	}
	s.order = append(slices.Delete(s.order, i, i+1), id)
	return true
}

// Lower moves a window to just behind another and reports whether the order
// changed.
func (s *Stack) Lower(id, behind WindowID) bool {
	i, j := slices.Index(s.order, id), slices.Index(s.order, behind)
	if i < 0 || j < 0 || i == j || i == j-1 {
		return false
	}
	order := slices.Delete(slices.Clone(s.order), i, i+1)
	s.order = slices.Insert(order, slices.Index(order, behind), id)
	return true
}

// IDs returns the windows back to front.
func (s *Stack) IDs() []WindowID {
	return slices.Clone(s.order)
}
