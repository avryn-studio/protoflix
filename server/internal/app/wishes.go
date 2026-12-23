package app

import (
	"context"
	"errors"
	"log/slog"
	"strconv"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/notify"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
)

// lookForWishes tells each account, once, when a film it wished for has arrived
// where it can see it: one more look for the arrivals' watcher.
func lookForWishes(db *sqlitedb.DB, cat *catalog.Service, notes *notify.Service, log *slog.Logger) func(context.Context) {
	accounts := fedAccounts{sqlstore.New(db)}
	return func(ctx context.Context) {
		if err := lookAtWishes(ctx, accounts, cat, notes); err != nil && ctx.Err() == nil {
			log.WarnContext(ctx, "wishes: arrivals not told", slog.Any("error", err))
		}
	}
}

func lookAtWishes(ctx context.Context, accounts fedAccounts, cat *catalog.Service, notes *notify.Service) error {
	who, err := cat.Wishers(ctx)
	if err != nil {
		return err
	}
	// One account that cannot be told keeps none of the others waiting.
	var failed error
	for _, a := range who {
		p, ok, err := accounts.Principal(ctx, a)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		if !ok {
			continue
		}
		err = cat.TellArrived(ctx, p, func(w catalog.ArrivedWish) error {
			return notes.Add(ctx, notify.Notification{Account: &a, Kind: notify.WishArrived,
				Params: map[string]string{"name": w.Wish.Title, "item": id.Encode(id.Item, w.ItemID)},
				// Wished again after it left: told again.
				Key: "wish:" + a.String() + ":" + w.Wish.Provider + "-" + w.Wish.ExternalID + ":" + strconv.FormatInt(w.Wish.AddedAt.UnixMilli(), 10)})
		})
		failed = errors.Join(failed, err)
	}
	return failed
}
