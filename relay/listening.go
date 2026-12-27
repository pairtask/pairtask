package relay

// Listening: the workspace keeps a connection open to this relay in the
// space now, so a member can reach it through the relay at once.
func (s *Service) Listening(space, workspace string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.slots[slotKey{space, workspace}] != nil
}
