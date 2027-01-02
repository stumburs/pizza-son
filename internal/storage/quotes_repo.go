package storage

import "context"

type QuoteRow struct {
	Position  int
	Text      string
	AddedBy   string
	CreatedAt string
}

type AllQuoteRow struct {
	Platform  string
	Channel   string
	Position  int
	Text      string
	AddedBy   string
	CreatedAt string
}

type EmoteRow struct {
	Position int
	Name     string
	ID       string
}

type AllEmoteRow struct {
	Platform string
	Channel  string
	Position int
	Name     string
	ID       string
}

func (db *DB) ListQuotes(ctx context.Context, platform, channel string) ([]QuoteRow, error) {
	rows, err := db.q.ListQuotes(ctx, ListQuotesParams{Platform: platform, Channel: channel})
	if err != nil {
		return nil, err
	}
	out := make([]QuoteRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, QuoteRow{
			Position:  int(row.Position),
			Text:      row.Text,
			AddedBy:   row.AddedBy,
			CreatedAt: unixToDateTextUTC(row.CreatedAtS),
		})
	}
	return out, nil
}

func (db *DB) ListAllQuotes(ctx context.Context) ([]AllQuoteRow, error) {
	rows, err := db.q.ListAllQuotes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AllQuoteRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, AllQuoteRow{
			Platform:  row.Platform,
			Channel:   row.Channel,
			Position:  int(row.Position),
			Text:      row.Text,
			AddedBy:   row.AddedBy,
			CreatedAt: unixToDateTextUTC(row.CreatedAtS),
		})
	}
	return out, nil
}

func (db *DB) AddQuote(ctx context.Context, platform, channel, text, addedBy, createdAt string) (int, error) {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	maxPos, err := q.GetMaxQuotePosition(ctx, GetMaxQuotePositionParams{Platform: platform, Channel: channel})
	if err != nil {
		return 0, err
	}
	next := int(maxPos) + 1
	if err := q.InsertQuote(ctx, InsertQuoteParams{
		Platform: platform, Channel: channel, Position: int64(next),
		Text: text, AddedBy: addedBy, CreatedAtS: dateTextToUnixUTC(createdAt),
	}); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return next, nil
}

func (db *DB) ReplaceChannelQuotes(ctx context.Context, platform, channel string, quotes []QuoteRow) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteChannelQuotes(ctx, DeleteChannelQuotesParams{Platform: platform, Channel: channel}); err != nil {
		return err
	}
	for i, quote := range quotes {
		if err := q.InsertQuote(ctx, InsertQuoteParams{
			Platform: platform, Channel: channel, Position: int64(i + 1),
			Text: quote.Text, AddedBy: quote.AddedBy, CreatedAtS: dateTextToUnixUTC(quote.CreatedAt),
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (db *DB) ListAllEmotes(ctx context.Context) ([]AllEmoteRow, error) {
	rows, err := db.q.ListAllEmotes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AllEmoteRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, AllEmoteRow{
			Platform: row.Platform,
			Channel:  row.Channel,
			Position: int(row.Position),
			Name:     row.Name,
			ID:       row.EmoteID,
		})
	}
	return out, nil
}

func (db *DB) ListChannelEmotes(ctx context.Context, platform, channel string) ([]EmoteRow, error) {
	rows, err := db.q.ListChannelEmotes(ctx, ListChannelEmotesParams{Platform: platform, Channel: channel})
	if err != nil {
		return nil, err
	}
	out := make([]EmoteRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, EmoteRow{Position: int(row.Position), Name: row.Name, ID: row.EmoteID})
	}
	return out, nil
}

func (db *DB) ReplaceChannelEmotes(ctx context.Context, platform, channel string, emotes []EmoteRow) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteChannelEmotes(ctx, DeleteChannelEmotesParams{Platform: platform, Channel: channel}); err != nil {
		return err
	}
	for i, emote := range emotes {
		if err := q.InsertEmote(ctx, InsertEmoteParams{
			Platform: platform, Channel: channel, Position: int64(i),
			Name: emote.Name, EmoteID: emote.ID,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}
