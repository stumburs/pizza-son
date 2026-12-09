package commands

import (
	"pizza-son/internal/bot"
)

func init() {
	Register(bot.Command{
		Name:        "place",
		Description: "Shameless clone of Reddit's r/place - https://pizzason.stumburs.id.lv/place",
		Usage:       "!place",
		Category:    bot.CategoryFun,
		Permission:  bot.All,
		Examples: []bot.CommandExample{
			{Input: "!place", Output: "Shameless clone of Reddit's r/place - https://pizzason.stumburs.id.lv/place"},
		},
		Handler: func(ctx bot.CommandContext) {
			ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "Shameless clone of Reddit's r/place - https://pizzason.stumburs.id.lv/place")
		},
	})
}
