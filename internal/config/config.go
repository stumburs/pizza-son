package config

import (
	"log"
	"os"

	"github.com/pelletier/go-toml/v2"
)

type StreamerLink struct {
	TwitchChannel  string `toml:"twitch_channel"`
	DiscordWebhook string `toml:"discord_webhook"`
	DiscordUserID  string `toml:"discord_user_id"` // UserID to ping the target person
}

// Notification is one Twitch -> Discord live notification target.
type Notification struct {
	TwitchChannel  string `toml:"twitch_channel"`
	DiscordWebhook string `toml:"discord_webhook"`
	Message        string `toml:"message"` // Custom ping message, supports {{channel}}, {{game}}, {{title}}. Defaults to "@everyone". Ping a role with "<@&ROLE_ID>".
}

// FluxerInstance is one Fluxer instance the bot connects to. Fluxer can be
// self-hosted, so every instance has its own endpoints, bot token and channel
// IDs. Origin defaults to the public fluxer.app instance and is discovered via
// its /.well-known/fluxer document.
type FluxerInstance struct {
	Origin   string   `toml:"origin"`
	Token    string   `toml:"token"`
	Channels []string `toml:"channels"` // Channel IDs the bot is allowed to participate in
}

type StorageConfig struct {
	Path string `toml:"path"`
}

type TrelloConfig struct {
	Key    string `toml:"key"`
	Token  string `toml:"token"`
	ListID string `toml:"list_id"`
}

type Config struct {
	Twitch struct {
		User            string `toml:"user"`
		ClientID        string `toml:"client_id"`
		ClientSecret    string `toml:"client_secret"`
		UserAccessToken string `toml:"user_access_token"`
		RefreshToken    string `toml:"refresh_token"`
	} `toml:"twitch"`

	Bot struct {
		Prefix       string   `toml:"prefix"`
		Channels     []string `toml:"channels"`
		IgnoredUsers []string `toml:"ignored_users"`
		Moderators   []string `toml:"moderators"`
		Supporters   []string `toml:"supporters"`
	} `toml:"bot"`

	Ollama struct {
		Host       string `toml:"host"`
		Model      string `toml:"model"`
		NumPredict *int   `toml:"num_predict"` // optional; nil lets Ollama use its default
		MaxHistory int    `toml:"max_history"`
	} `toml:"ollama"`

	Markov struct {
		AutosaveInterval int `toml:"autosave_interval"`
		LengthToGenerate int `toml:"length_to_generate"`
	} `toml:"markov"`

	Notifications []Notification `toml:"notifications"`

	STT struct {
		Enabled         bool   `toml:"enabled"`
		WhisperPath     string `toml:"whisper_path"`
		WhisperModel    string `toml:"whisper_model"`
		StreamlinkPath  string `toml:"streamlink_path"`
		FFmpegPath      string `toml:"ffmpeg_path"`
		CaptureInterval int    `toml:"capture_interval"`
	} `toml:"stt"`

	Discord struct {
		Token    string         `toml:"token"`
		Channels []string       `toml:"channels"` // List of channels IDs the bot is allowed to participate in
		Links    []StreamerLink `toml:"links"`    // Twitch - Discord
	} `toml:"discord"`

	Fluxer struct {
		Instances []FluxerInstance `toml:"instances"`
	} `toml:"fluxer"`

	Storage *StorageConfig `toml:"storage,omitempty"`
	Trello  TrelloConfig   `toml:"trello"`
}

var cfg *Config

func Load(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		log.Fatal("Failed to read config:", err)
	}

	var c Config
	if err := toml.Unmarshal(data, &c); err != nil {
		log.Fatal("Failed to parse config:", err)
	}

	cfg = &c
	log.Println("[Config] Config loaded")
}

func Get() *Config {
	if cfg == nil {
		log.Fatal("Config not loaded. Call config.Load() first.")
	}
	return cfg
}

// Current returns the loaded config, or nil when config.Load has not been
// called. It is intended for optional consumers such as the public site.
func Current() *Config {
	return cfg
}

func Reload(path string) {
	log.Println("[Config] Reloaded config from", path)
	Load(path)
}

func Save() error {
	data, err := toml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile("config.toml", data, 0644)
}
