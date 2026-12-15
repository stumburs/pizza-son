package commands

import (
	"fmt"
	"pizza-son/internal/bot"
	"pizza-son/internal/services"
	"strings"
)

func init() {
	Register(bot.Command{
		Name:        "addmap",
		Description: "Add a map to this channel's random map list. Requires moderator permissions.",
		Usage:       "!addmap <id|name>",
		Category:    bot.CategoryFun,
		Permission:  bot.Moderator,
		Examples: []bot.CommandExample{
			{Input: "!addmap MAP-NAME by Author/ID", Output: "Added map to the random map list! (3 total)"},
		},
		Handler: func(ctx bot.CommandContext) {
			if len(ctx.Args) == 0 {
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "Usage: !addmap <id|name>")
				return
			}
			text := strings.Join(ctx.Args, " ")
			count, added := services.RandomMapServiceInstance.Add(ctx.Message.Channel, text)
			if !added {
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "That map is already on the list.")
				return
			}
			ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, fmt.Sprintf("Added map to the random map list! (%d total)", count))
		},
	})

	Register(bot.Command{
		Name:        "removemap",
		Description: "Remove a map from this channel's random map list. Requires moderator permissions.",
		Usage:       "!removemap <id|name>",
		Category:    bot.CategoryFun,
		Permission:  bot.Moderator,
		Examples: []bot.CommandExample{
			{Input: "!removemap MAP-NAME by Author", Output: "Removed map from the random map list."},
		},
		Handler: func(ctx bot.CommandContext) {
			if len(ctx.Args) == 0 {
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "Usage: !removemap <id|name>")
				return
			}
			text := strings.Join(ctx.Args, " ")
			if !services.RandomMapServiceInstance.Remove(ctx.Message.Channel, text) {
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "That map was not found on the list.")
				return
			}
			ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "Removed map from the random map list.")
		},
	})

	Register(bot.Command{
		Name:        "randommap",
		Description: "Get a random map from this channel's saved map list.",
		Usage:       "!randommap",
		Category:    bot.CategoryFun,
		Examples: []bot.CommandExample{
			{Input: "!randommap", Output: "MAP-NAME by Author"},
		},
		Handler: func(ctx bot.CommandContext) {
			entry, ok := services.RandomMapServiceInstance.Random(ctx.Message.Channel)
			if !ok {
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "No maps saved yet! Add one with !addmap <id|name>")
				return
			}
			ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, entry)
		},
	})
}
