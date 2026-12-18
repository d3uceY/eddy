package server

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

// queryAX sends ax.query to the connected client and waits (2s, like the
// reference session.ax_query) for its ax.result.
func (s *Session) queryAX(ctx context.Context) (protocol.AXResultData, error) {
	qid := "axq_" + randomHex(8)
	ch := make(chan protocol.AXResultData, 1)
	s.mu.Lock()
	s.pendingAX[qid] = ch
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.pendingAX, qid); s.mu.Unlock() }()
	if err := s.emit(protocol.AXQuery, protocol.AXQueryData{QueryID: qid}); err != nil {
		return protocol.AXResultData{}, err
	}
	t := time.NewTimer(2 * time.Second)
	defer t.Stop()
	select {
	case r := <-ch:
		return r, nil
	case <-t.C:
		return protocol.AXResultData{}, errors.New("ax.query timed out")
	case <-ctx.Done():
		return protocol.AXResultData{}, ctx.Err()
	}
}

func elementDescribe(e protocol.AXElement) string {
	name := elementName(e)
	if name != "" {
		return elementRole(e) + " " + quoteElementText(truncateRunes(name, 80))
	}
	if a := strings.TrimSpace(e.Ancestor); a != "" {
		return elementRole(e) + " in " + quoteElementText(truncateRunes(a, 80))
	}
	return elementRole(e)
}

// axFeedbackAt is the focused-inspect feedback: elements under the crop
// centre, smallest (innermost) first, up to three.
func axFeedbackAt(label string, cx, cy int, r protocol.AXResultData) string {
	if len(r.Elements) == 0 {
		return ""
	}
	found := make([]protocol.AXElement, 0, 4)
	for _, e := range r.Elements {
		if e.W <= 0 || e.H <= 0 {
			continue
		}
		if cx >= e.X && cx < e.X+e.W && cy >= e.Y && cy < e.Y+e.H {
			found = append(found, e)
		}
	}
	if len(found) == 0 {
		return ""
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].W*found[i].H < found[j].W*found[j].H })
	descs := []string{}
	for i, e := range found {
		if i >= 3 {
			break
		}
		descs = append(descs, elementDescribe(e))
	}
	return "AX at inspect " + strings.TrimPrefix(label, "inspect ") + " center: " + strings.Join(descs, " < ")
}
