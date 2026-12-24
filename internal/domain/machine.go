package domain

// MachineID tells one machine from another. It is empty for one that cannot
// say which it is.
type MachineID string

// Same reports whether both are the same machine. One that cannot say is not
// the same as any: taking another machine for this one would have floe use its
// files and processes, while the opposite costs only conveniences.
func (m MachineID) Same(other MachineID) bool { return m != "" && m == other }
