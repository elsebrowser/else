package engine

import (
	"context"
	"fmt"

	"github.com/elsebrowser/else/internal/script/protocol"
	"github.com/hajimehoshi/ekuma"
)

// This path never sets dom.click or runs a pointer activation. The provider
// must record its own choice with the page's existing storage permissions.
func (s *Session) checkConsent(ctx context.Context, turn *protocol.Turn) error {
	if s.parentLink != nil {
		return nil
	}
	id := 0
	if !s.cookieAttempted {
		button := protocol.CookieRejectButton(s.dom.nodes[1])
		if button == nil {
			return nil
		}
		id = s.dom.id(button)
	}
	v, err := s.workers.page.ask(ctx, "consent.js", fmt.Sprintf("host.cookieRefusal(%d)", id))
	if err != nil {
		if !scriptException(err) {
			return err
		}
		s.cookieAttempted = true
		turn.CookieOutcome = "attempted"
		return nil
	}
	if v.Type() == ekuma.TypeString && (v.String() == "attempted" || v.String() == "rejected") {
		s.cookieAttempted = true
		turn.CookieOutcome = v.String()
	}
	return nil
}
