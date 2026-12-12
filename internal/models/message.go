package models

type Platform string

const (
	PlatformTwitch  Platform = "twitch"
	PlatformDiscord Platform = "discord"
	PlatformFluxer  Platform = "fluxer"
)

// IsDiscordLike reports whether the platform uses the Discord API shape for
// messages, users and replies. Fluxer is a Discord-compatible alternative, so
// code that behaves differently for Discord should include it as well.
func (p Platform) IsDiscordLike() bool {
	return p == PlatformDiscord || p == PlatformFluxer
}

// DisplayName returns a human readable name for the platform.
func (p Platform) DisplayName() string {
	switch p {
	case PlatformTwitch:
		return "Twitch"
	case PlatformDiscord:
		return "Discord"
	case PlatformFluxer:
		return "Fluxer"
	default:
		return string(p)
	}
}

type Message struct {
	ID           string
	Channel      string
	Platform     Platform
	User         MessageUser
	Text         string
	Reply        *ParentMessage
	FirstMessage bool
}

type MessageUser struct {
	ID            string
	Name          string
	DisplayName   string
	IsBroadcaster bool
	IsMod         bool
	IsSupporter   bool
	IsVIP         bool
	IsSubscriber  bool
}

type ParentMessage struct {
	ParentMsgID       string
	ParentMsgBody     string
	ParentDisplayName string
}
