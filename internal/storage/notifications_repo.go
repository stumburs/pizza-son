package storage

import (
	"context"
	"database/sql"
)

type NotificationState struct {
	Platform            string
	Channel             string
	Webhook             string
	MessageID           string
	Message             string
	StartedAtNs         *int64
	LastLiveAtNs        *int64
	InfoGameName        string
	InfoStreamTitle     string
	InfoChannelName     string
	InfoViewerCount     int
	InfoChannelTagsJSON string
	InfoThumbnailURL    string
	InfoStartedAtNs     *int64
}

func (db *DB) LoadNotifications(ctx context.Context) ([]NotificationState, error) {
	rows, err := db.q.ListNotifications(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]NotificationState, 0, len(rows))
	for _, row := range rows {
		out = append(out, NotificationState{
			Platform:            row.Platform,
			Channel:             row.Channel,
			Webhook:             row.Webhook,
			MessageID:           row.MessageID,
			Message:             row.Message,
			StartedAtNs:         nullInt64ToPtr(row.StartedAtNs),
			LastLiveAtNs:        nullInt64ToPtr(row.LastLiveAtNs),
			InfoGameName:        row.InfoGameName,
			InfoStreamTitle:     row.InfoStreamTitle,
			InfoChannelName:     row.InfoChannelName,
			InfoViewerCount:     int(row.InfoViewerCount),
			InfoChannelTagsJSON: row.InfoChannelTagsJson,
			InfoThumbnailURL:    row.InfoThumbnailUrl,
			InfoStartedAtNs:     nullInt64ToPtr(row.InfoStartedAtNs),
		})
	}
	return out, nil
}

func (db *DB) ReplaceNotifications(ctx context.Context, rows []NotificationState) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	if err := q.DeleteAllNotifications(ctx); err != nil {
		return err
	}
	for _, row := range rows {
		if err := q.InsertNotification(ctx, InsertNotificationParams{
			Platform:            row.Platform,
			Channel:             row.Channel,
			Webhook:             row.Webhook,
			MessageID:           row.MessageID,
			Message:             row.Message,
			StartedAtNs:         nullInt64(row.StartedAtNs),
			LastLiveAtNs:        nullInt64(row.LastLiveAtNs),
			InfoGameName:        row.InfoGameName,
			InfoStreamTitle:     row.InfoStreamTitle,
			InfoChannelName:     row.InfoChannelName,
			InfoViewerCount:     int64(row.InfoViewerCount),
			InfoChannelTagsJson: row.InfoChannelTagsJSON,
			InfoThumbnailUrl:    row.InfoThumbnailURL,
			InfoStartedAtNs:     nullInt64(row.InfoStartedAtNs),
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func nullInt64ToPtr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}
