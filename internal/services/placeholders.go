package services

import (
	"pizza-son/internal/models"
	"strconv"
	"strings"
	"time"
)

func FillPlaceholders(msg models.Message, prompt string) string {
	var channelInfo StreamInfo

	if msg.Platform == models.PlatformTwitch {
		channelInfo = TwitchServiceInstance.GetStreamInfo(msg.Channel)
	} else {
		channelInfo = StreamInfo{
			ChannelName: msg.Platform.DisplayName(),
			GameName:    "N/A",
			StreamTitle: "Not a Twitch Stream",
		}
	}

	replacer := strings.NewReplacer(
		"{{game_name}}", channelInfo.GameName,
		"{{channel_name}}", channelInfo.ChannelName,
		"{{stream_title}}", channelInfo.StreamTitle,
		"{{channel_tags}}", strings.Join(channelInfo.ChannelTags, ", "),
		"{{viewer_count}}", strconv.Itoa(channelInfo.ViewerCount),
		"{{thumbnail_url}}", channelInfo.ThumbnailURL,
		"{{is_live}}", strconv.FormatBool(msg.Platform == models.PlatformTwitch && !channelInfo.StartedAt.IsZero()),
		"{{time_cest}}", func() string {
			loc, _ := time.LoadLocation("Europe/Paris") // CEST
			return time.Now().In(loc).Format("2006-01-02 15:04")
		}(),
		"{{tminfo}}", func() string {
			if TMKnowledgeServiceInstance == nil {
				return ""
			}
			return TMKnowledgeServiceInstance.GetKnowledgeText()
		}(),
	)

	result := replacer.Replace(prompt)

	return result
}
