package services

import (
	"context"
	"path/filepath"
	"pizza-son/internal/models"
	"pizza-son/internal/storage"
	"testing"
	"time"
)

func testActivityMessage(channel, name, text string) models.Message {
	return models.Message{
		Channel:  channel,
		Platform: models.PlatformTwitch,
		Text:     text,
		User: models.MessageUser{
			ID:   name + "-id",
			Name: name,
		},
	}
}

func newActivityTestDB(t *testing.T) (*storage.DB, *ActivityService) {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "pizza-son.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, newActivityService(db)
}

func TestActivityServiceRecordsAndAggregates(t *testing.T) {
	db, svc := newActivityTestDB(t)
	defer svc.Close()

	at := func(hour, minute int) time.Time {
		return time.Date(2026, 10, 25, hour, minute, 0, 0, time.Local)
	}

	now := at(13, 5)
	svc.now = func() time.Time { return now }

	alice := testActivityMessage("Pizza_TM", "Alice", "hello")
	svc.LogMessage(alice, false)

	now = at(13, 10)
	svc.LogCommand(alice, "bertcheck")

	now = at(14, 0)
	svc.LogListener(alice, "bert")

	now = at(14, 5)
	bob := testActivityMessage("pizza_tm", "Bob", "hi")
	svc.LogMessage(bob, true)

	channel, ok := svc.ChannelStats("pizza_tm")
	if !ok {
		t.Fatal("channel stats not found")
	}
	if channel.Platform != models.PlatformTwitch {
		t.Errorf("platform = %q, want %q", channel.Platform, models.PlatformTwitch)
	}
	if channel.Messages.Total != 2 {
		t.Errorf("messages = %d, want 2", channel.Messages.Total)
	}
	if channel.Messages.Daily["2026-10-25"] != 2 {
		t.Errorf("daily messages = %d, want 2", channel.Messages.Daily["2026-10-25"])
	}
	if channel.Messages.Hourly["2026-10-25 13:00"] != 1 || channel.Messages.Hourly["2026-10-25 14:00"] != 1 {
		t.Errorf("hourly messages = %#v, want one at 13:00 and one at 14:00", channel.Messages.Hourly)
	}
	if channel.Commands.Total != 1 || channel.Commands.Daily["2026-10-25"] != 1 {
		t.Errorf("commands = %#v, want total 1 for the day", channel.Commands)
	}
	if channel.CommandUsage["bertcheck"] != 1 {
		t.Errorf("command usage = %#v, want bertcheck=1", channel.CommandUsage)
	}
	if channel.Listeners.Total != 1 || channel.ListenerUsage["bert"] != 1 {
		t.Errorf("listeners = %#v, usage = %#v, want bert=1", channel.Listeners, channel.ListenerUsage)
	}
	if len(channel.Users) != 2 {
		t.Fatalf("users = %d, want 2", len(channel.Users))
	}

	aliceStats := channel.Users["alice"]
	if aliceStats == nil {
		t.Fatal("alice stats not found")
	}
	if aliceStats.Messages != 1 || aliceStats.Commands != 1 || aliceStats.ListenerActivations != 1 {
		t.Errorf("alice stats = %#v", aliceStats)
	}
	if !aliceStats.FirstSeen.Equal(at(13, 5)) {
		t.Errorf("alice first seen = %v, want %v", aliceStats.FirstSeen, at(13, 5))
	}
	if !aliceStats.LastSeen.Equal(at(14, 0)) {
		t.Errorf("alice last seen = %v, want %v", aliceStats.LastSeen, at(14, 0))
	}

	user, ok := svc.UserStats("ALICE")
	if !ok {
		t.Fatal("user stats not found")
	}
	if user.Messages != 1 || user.Commands != 1 || user.ListenerActivations != 1 {
		t.Errorf("user stats = %#v", user)
	}
	if _, ok := user.Channels["pizza_tm"]; !ok {
		t.Errorf("user channels = %#v, want pizza_tm", user.Channels)
	}

	site := svc.SiteStats()
	siteChannel, ok := site.Channels["pizza_tm"]
	if !ok {
		t.Fatalf("site stats channel missing: %#v", site.Channels)
	}
	if siteChannel.Messages != 2 || siteChannel.Commands != 1 || siteChannel.ListenerActivations != 1 {
		t.Errorf("site channel totals = %#v", siteChannel)
	}
	if siteChannel.Users != 2 || siteChannel.CommandUsage["bertcheck"] != 1 || siteChannel.ListenerUsage["bert"] != 1 {
		t.Errorf("site channel details = %#v", siteChannel)
	}

	global := svc.GlobalStats()
	if global.TotalMessages != 2 || global.TotalCommands != 1 || global.TotalListenerActivations != 1 {
		t.Errorf("global stats = %#v", global)
	}
	if global.UniqueUsers != 2 {
		t.Errorf("unique users = %d, want 2", global.UniqueUsers)
	}
	if global.ChannelCount != 1 {
		t.Errorf("channel count = %d, want 1", global.ChannelCount)
	}
	if global.Channels["pizza_tm"].Messages != 2 {
		t.Errorf("global channel summary = %#v", global.Channels["pizza_tm"])
	}

	svc.Close()

	events, err := db.ListActivityEvents(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 4 {
		t.Fatalf("events = %d, want 4", len(events))
	}
	if events[1].Kind != string(ActivityCommand) || events[1].Target != "bertcheck" {
		t.Errorf("second event = %#v, want bertcheck command", events[1])
	}
	if events[2].Kind != string(ActivityListener) || events[2].Target != "bert" {
		t.Errorf("third event = %#v, want bert listener", events[2])
	}
	if !events[3].IsCommand {
		t.Error("fourth event should be flagged as a command message")
	}

	reloaded := newActivityService(db)
	channel, ok = reloaded.ChannelStats("pizza_tm")
	if !ok {
		t.Fatal("reloaded channel stats not found")
	}
	if channel.Messages.Total != 2 || channel.Commands.Total != 1 || channel.Listeners.Total != 1 {
		t.Errorf("reloaded channel stats = %#v", channel)
	}
	if channel.CommandUsage["bertcheck"] != 1 || channel.ListenerUsage["bert"] != 1 {
		t.Errorf("reloaded usage = %#v / %#v", channel.CommandUsage, channel.ListenerUsage)
	}
}

func TestActivityMetricAdd(t *testing.T) {
	var metric ActivityMetric
	ts := time.Date(2026, 10, 25, 23, 59, 0, 0, time.UTC)
	metric.add(ts)
	metric.add(ts)

	if metric.Total != 2 {
		t.Errorf("total = %d, want 2", metric.Total)
	}
	if metric.Daily["2026-10-25"] != 2 {
		t.Errorf("daily = %#v", metric.Daily)
	}
	if metric.Hourly["2026-10-25 23:00"] != 2 {
		t.Errorf("hourly = %#v", metric.Hourly)
	}
}
