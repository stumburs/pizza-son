package storage

import (
	"context"
	"sort"
)

type ChannelSettingsState struct {
	Platform          string
	Channel           string
	DisabledCommands  map[string]bool
	DisabledListeners map[string]bool
	HasToggleSnapshot bool
	SnapshotCommands  map[string]bool
	SnapshotListeners map[string]bool
}

func (s ChannelSettingsState) key() string {
	return s.Platform + "\x00" + s.Channel
}

func (db *DB) LoadAllChannelSettings(ctx context.Context) ([]ChannelSettingsState, error) {
	headers, err := db.q.ListChannelSettings(ctx)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]*ChannelSettingsState, len(headers))
	order := make([]string, 0, len(headers))
	for _, row := range headers {
		key := row.Platform + "\x00" + row.Channel
		byKey[key] = &ChannelSettingsState{
			Platform:          row.Platform,
			Channel:           row.Channel,
			DisabledCommands:  make(map[string]bool),
			DisabledListeners: make(map[string]bool),
			HasToggleSnapshot: row.HasToggleSnapshot != 0,
			SnapshotCommands:  make(map[string]bool),
			SnapshotListeners: make(map[string]bool),
		}
		order = append(order, key)
	}
	switches, err := db.q.ListAllChannelSettingSwitches(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range switches {
		state := byKey[row.Platform+"\x00"+row.Channel]
		if state == nil {
			continue
		}
		if row.Kind == "command" {
			state.DisabledCommands[row.Name] = true
		} else if row.Kind == "listener" {
			state.DisabledListeners[row.Name] = true
		}
	}
	snapshotSwitches, err := db.q.ListAllChannelSettingSnapshotSwitches(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range snapshotSwitches {
		state := byKey[row.Platform+"\x00"+row.Channel]
		if state == nil {
			continue
		}
		if row.Kind == "command" {
			state.SnapshotCommands[row.Name] = true
		} else if row.Kind == "listener" {
			state.SnapshotListeners[row.Name] = true
		}
	}
	out := make([]ChannelSettingsState, 0, len(order))
	sort.Strings(order)
	for _, key := range order {
		out = append(out, *byKey[key])
	}
	return out, nil
}

func (db *DB) ReplaceChannelSettings(ctx context.Context, state ChannelSettingsState) error {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := db.q.WithTx(tx)
	hasSnapshot := int64(0)
	if state.HasToggleSnapshot {
		hasSnapshot = 1
	}
	if err := q.UpsertChannelSettings(ctx, UpsertChannelSettingsParams{
		Platform:          state.Platform,
		Channel:           state.Channel,
		HasToggleSnapshot: hasSnapshot,
	}); err != nil {
		return err
	}
	if err := q.DeleteChannelSettingSwitches(ctx, DeleteChannelSettingSwitchesParams{
		Platform: state.Platform, Channel: state.Channel,
	}); err != nil {
		return err
	}
	if err := q.DeleteChannelSettingSnapshotSwitches(ctx, DeleteChannelSettingSnapshotSwitchesParams{
		Platform: state.Platform, Channel: state.Channel,
	}); err != nil {
		return err
	}
	insert := func(kind string, name string, snapshot bool) error {
		if snapshot {
			return q.InsertChannelSettingSnapshotSwitch(ctx, InsertChannelSettingSnapshotSwitchParams{
				Platform: state.Platform, Channel: state.Channel, Kind: kind, Name: name,
			})
		}
		return q.InsertChannelSettingSwitch(ctx, InsertChannelSettingSwitchParams{
			Platform: state.Platform, Channel: state.Channel, Kind: kind, Name: name,
		})
	}
	commands := sortedTrueKeys(state.DisabledCommands)
	for _, name := range commands {
		if err := insert("command", name, false); err != nil {
			return err
		}
	}
	listeners := sortedTrueKeys(state.DisabledListeners)
	for _, name := range listeners {
		if err := insert("listener", name, false); err != nil {
			return err
		}
	}
	if state.HasToggleSnapshot {
		for _, name := range sortedTrueKeys(state.SnapshotCommands) {
			if err := insert("command", name, true); err != nil {
				return err
			}
		}
		for _, name := range sortedTrueKeys(state.SnapshotListeners) {
			if err := insert("listener", name, true); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func sortedTrueKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for key, value := range m {
		if value {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}
