package app

import (
	"context"
	"log/slog"

	"protoflix/server/internal/advice"
	advsqlstore "protoflix/server/internal/advice/sqlstore"
	"protoflix/server/internal/catalog"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/notify"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
)

// adviceAccounts reads accounts for the titles advised between them.
type adviceAccounts struct{ fedAccounts }

func (a adviceAccounts) People(ctx context.Context) ([]advice.Person, error) {
	accs, err := a.st.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]advice.Person, 0, len(accs))
	for _, acc := range accs {
		if acc.State != identity.StateDisabled {
			out = append(out, advice.Person{ID: acc.ID, Name: acc.DisplayName, Color: acc.Color})
		}
	}
	return out, nil
}

// newAdvice wires « Conseillé par un proche » to the catalogue, the accounts and the notifications.
func newAdvice(db *sqlitedb.DB, cat *catalog.Service, bus *events.Bus, notes *notify.Service, log *slog.Logger) *advice.Service {
	return advice.New(advice.Options{Store: advsqlstore.New(db), Accounts: adviceAccounts{fedAccounts{sqlstore.New(db)}}, Titles: cat, Bus: bus,
		// Who advises, never what: a notification is read for a month, whatever became of the rights since.
		Notify: func(ctx context.Context, to, adv id.ID, from string) error {
			return notes.Add(ctx, notify.Notification{Account: &to, Kind: notify.AdviceReceived, Params: map[string]string{"from": from}, Key: "advice:" + id.Encode(id.Advice, adv)})
		},
		Logger: log.With(slog.String("component", "advice"))})
}
