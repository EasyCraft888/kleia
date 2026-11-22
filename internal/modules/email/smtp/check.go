package smtp

import (
	"context"
	"fmt"

	"github.com/emersion/go-sasl"
)

// Check tests the account as the connection test of the settings does: it
// connects, secures the connection, authenticates and quits. It never
// starts a message: no MAIL, RCPT or DATA.
func (s *Sender) Check(ctx context.Context) error {
	password, err := s.secrets.Get(ctx, s.acc.Password)
	if err != nil {
		return fmt.Errorf("email: read the account password: %w", err)
	}
	c, err := s.connect(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	if err := c.Auth(sasl.NewPlainClient("", s.acc.Username, password)); err != nil {
		return authFailure(ctx, err)
	}
	_ = c.Quit() // authenticated: the end of the session is not a failure of the account
	return nil
}
