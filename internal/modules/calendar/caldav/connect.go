package caldav

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/module"
)

// Connect is the connect step of a caldav account (ADR 0028): the URL
// checked, the server signed in with the typed password, its calendars
// found; one identity per calendar that can be written (every calendar
// when none can), to choose the default one from. It stores nothing: the
// password is saved as typed.
func Connect(opts ...Option) calendar.ConnectFunc {
	return func(ctx context.Context, r calendar.ConnectRequest) ([]module.Identity, error) {
		if err := Check(ctx, r); err != nil {
			return nil, err
		}
		acc := calendar.Account{ID: r.AccountID, Kind: calendar.KindCalDAV, Config: r.Config}
		a, err := New(acc, r.Secrets, opts...)
		if err != nil {
			return nil, err
		}
		infos, err := a.Calendars(ctx)
		if err != nil {
			return nil, err
		}
		writable := make([]calendar.Info, 0, len(infos))
		for _, i := range infos {
			if !i.ReadOnly {
				writable = append(writable, i)
			}
		}
		if len(writable) == 0 {
			writable = infos
		}
		if len(writable) == 0 {
			return nil, fmt.Errorf("%w: the server has no calendar", calendar.ErrInvalidAccount)
		}
		sort.SliceStable(writable, func(i, j int) bool { return writable[i].Name < writable[j].Name })
		names := map[string]int{}
		for _, i := range writable {
			names[i.Name]++
		}
		out := make([]module.Identity, 0, len(writable))
		for _, i := range writable {
			path, err := json.Marshal(i.ID)
			if err != nil {
				return nil, fmt.Errorf("caldav: %w", err)
			}
			label := i.Name
			if names[i.Name] > 1 {
				label += " (" + i.ID + ")"
			}
			out = append(out, module.Identity{Address: label, Config: map[string]json.RawMessage{"calendar": path}})
		}
		return out, nil
	}
}
