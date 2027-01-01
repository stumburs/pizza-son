package commands

import (
	"context"
	"fmt"
	"log"
	"pizza-son/internal/bot"
	"pizza-son/internal/services"
	"pizza-son/internal/storage"
	"strings"
	"time"
)

type SignupEntry struct {
	UserID              string `json:"user_id"`
	Username            string `json:"username"`
	DisplayName         string `json:"display_name"`
	TwitchURL           string `json:"twitch_url"`
	SignedUpAt          string `json:"signed_up_at"`
	SignedUpFrom        string `json:"signed_up_from"`
	SignedUpFromViewers int    `json:"signed_up_from_viewers"`
	FirstMessage        bool   `json:"first_message"`
}

type SignupRepository interface {
	ListSignups(ctx context.Context) ([]storage.SignupRecord, error)
	InsertSignup(ctx context.Context, row storage.SignupRecord) error
}

var signupRepo SignupRepository

func SetSignupRepository(repo SignupRepository) {
	signupRepo = repo
}

func loadSignups() ([]SignupEntry, error) {
	if signupRepo == nil {
		return []SignupEntry{}, nil
	}
	rows, err := signupRepo.ListSignups(context.Background())
	if err != nil {
		return nil, err
	}
	entries := make([]SignupEntry, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, SignupEntry{
			UserID:              row.UserID,
			Username:            row.Username,
			DisplayName:         row.DisplayName,
			TwitchURL:           row.TwitchURL,
			SignedUpAt:          time.Unix(row.SignedUpAtS, 0).Format(time.RFC3339),
			SignedUpFrom:        row.Channel,
			SignedUpFromViewers: row.SignedUpFromViewers,
			FirstMessage:        row.FirstMessage,
		})
	}
	return entries, nil
}

func saveSignup(entry SignupEntry) error {
	if signupRepo == nil {
		return nil
	}
	signedUpAt, err := time.Parse(time.RFC3339, entry.SignedUpAt)
	if err != nil {
		signedUpAt = time.Now()
	}
	return signupRepo.InsertSignup(context.Background(), storage.SignupRecord{
		Platform:            "twitch",
		Channel:             entry.SignedUpFrom,
		UserID:              entry.UserID,
		Username:            entry.Username,
		DisplayName:         entry.DisplayName,
		TwitchURL:           entry.TwitchURL,
		SignedUpAtS:         signedUpAt.Unix(),
		SignedUpFromViewers: entry.SignedUpFromViewers,
		FirstMessage:        entry.FirstMessage,
	})
}

func init() {
	Register(bot.Command{
		Name:        "signup",
		Description: "Sign up to have the bot added to your channel. Your channel will be manually reviewed to determine whether it meets certain criteria. Having pizza_son added to your channel might take a day or two after passing the criteria.",
		Usage:       "!signup",
		Category:    bot.CategoryUtility,
		Examples: []bot.CommandExample{
			{Input: "!signup", Output: "You have been added to the signup list, fantastic_streamer4235! Please wait for manual review."},
		},
		Handler: func(ctx bot.CommandContext) {
			// Exclude Discord
			if ctx.Message.Platform.IsDiscordLike() {
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "This is a Twitch exclusive command.")
				return
			}
			entries, err := loadSignups()
			if err != nil {
				log.Println("[Signup] Failed to load signups:", err)
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "Something went wrong, please try again later.")
				return
			}

			// Check for duplicates
			for _, e := range entries {
				if strings.EqualFold(e.UserID, ctx.Message.User.ID) {
					ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "You've already signed up! Please wait for manual review.")
					return
				}
			}

			info := services.TwitchServiceInstance.GetStreamInfo(ctx.Message.Channel)

			entry := SignupEntry{
				UserID:              ctx.Message.User.ID,
				Username:            ctx.Message.User.Name,
				DisplayName:         ctx.Message.User.DisplayName,
				TwitchURL:           "https://twitch.tv/" + ctx.Message.User.Name,
				SignedUpAt:          time.Now().Format(time.RFC3339),
				SignedUpFrom:        ctx.Message.Channel,
				SignedUpFromViewers: info.ViewerCount,
				FirstMessage:        ctx.Message.FirstMessage,
			}

			if err := saveSignup(entry); err != nil {
				log.Println("[Signup] Failed to save signups:", err)
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "Something went wrong, please try again later.")
				return
			}

			log.Printf("[Signup] New signup: %s (%s)", entry.DisplayName, entry.TwitchURL)
			ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, fmt.Sprintf("You have been added to the signup list, %s! Please wait for manual review.", ctx.Message.User.DisplayName))
		},
	})
}
