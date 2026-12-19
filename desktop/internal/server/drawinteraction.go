package server

// UserDismissedDraw records a drawing the user dismissed from the overlay's
// close button. It is the same planner note a client's draw.event leaves.
func (s *Server) UserDismissedDraw(ids []string) {
	ss, err := s.singleSession()
	if err != nil {
		return
	}
	ss.addDrawNote(drawFeedbackLine("dismissed", ids, "user"))
}
