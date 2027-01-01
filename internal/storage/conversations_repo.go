package storage

import "context"

type ConversationPairRow struct {
	Input    string
	Response string
}

func (db *DB) LoadConversationPairs(ctx context.Context, platform, channel string) ([]ConversationPairRow, bool, error) {
	count, err := db.q.ConversationChannelExists(ctx, ConversationChannelExistsParams{Platform: platform, Channel: channel})
	if err != nil {
		return nil, false, err
	}
	if count == 0 {
		return nil, false, nil
	}
	rows, err := db.q.ListConversationPairs(ctx, ListConversationPairsParams{Platform: platform, Channel: channel})
	if err != nil {
		return nil, false, err
	}
	out := make([]ConversationPairRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, ConversationPairRow{Input: row.Input, Response: row.Response})
	}
	return out, true, nil
}

func (db *DB) ReplaceConversationPairs(ctx context.Context, platform, channel string, pairs []ConversationPairRow) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.UpsertConversationChannel(ctx, UpsertConversationChannelParams{Platform: platform, Channel: channel}); err != nil {
		return err
	}
	if err := q.DeleteConversationPairs(ctx, DeleteConversationPairsParams{Platform: platform, Channel: channel}); err != nil {
		return err
	}
	for i, pair := range pairs {
		if err := q.InsertConversationPair(ctx, InsertConversationPairParams{
			Platform: platform, Channel: channel, Position: int64(i),
			Input: pair.Input, Response: pair.Response,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}
