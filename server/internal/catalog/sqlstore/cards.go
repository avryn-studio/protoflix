package sqlstore

import (
	"context"
	"database/sql"
	"time"

	"protoflix/server/internal/platform/id"
)

// ChosenCards names, among items, those chosen by hand to make their card.
func (s *Store) ChosenCards(ctx context.Context, items []id.ID) (map[id.ID]bool, error) {
	out := map[id.ID]bool{}
	if len(items) == 0 {
		return out, nil
	}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT item_id FROM item_card_choices
WHERE item_id IN (SELECT unhex(value) FROM json_each(?))`, libsArg(items))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		it, err := id.FromBytes(b)
		if err != nil {
			return nil, err
		}
		out[it] = true
	}
	return out, rows.Err()
}

// ChooseCard makes item its group's card, forgetting the choice of its twins.
func (s *Store) ChooseCard(ctx context.Context, item id.ID, twins []id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM item_card_choices WHERE item_id IN (SELECT unhex(value) FROM json_each(?))`, libsArg(twins)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO item_card_choices (item_id, chosen_at) VALUES (?, ?)
ON CONFLICT (item_id) DO UPDATE SET chosen_at = excluded.chosen_at`, item.Bytes(), time.Now().UnixMilli())
		return err
	})
}

// ClearCard goes back to the automatic choice for item's group.
func (s *Store) ClearCard(ctx context.Context, items []id.ID) error {
	_, err := s.db.Writer().ExecContext(ctx, `DELETE FROM item_card_choices WHERE item_id IN (SELECT unhex(value) FROM json_each(?))`, libsArg(items))
	return err
}
