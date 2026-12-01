package service

// Health reports process availability, not broker connectivity.
type Health struct{}

func (Health) Status() string { return "ok" }
