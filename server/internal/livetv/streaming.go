package livetv

// Streaming counts the channels being watched or recorded right now.
func (s *Service) Streaming() int {
	if s.cfg.Hub == nil {
		return 0
	}
	return s.cfg.Hub.Active()
}
