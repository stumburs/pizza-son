package commands

import (
	"fmt"
	"log"
	"math/rand/v2"
	"pizza-son/internal/bot"
	"pizza-son/internal/models"
	"pizza-son/internal/services"
	"strings"
	"sync"
	"time"
)

// bertStatsURL is the public dashboard the !bertstats command links to.
const bertStatsURL = "https://pizzason.stumburs.id.lv/bertstats"

type TrollRule struct {
	User     string
	Chance   float64
	Response string
	Channel  string
}

var trollRules = []TrollRule{
	{
		User:     "itzkxtee",
		Chance:   0.2,
		Response: "camembert",
		Channel:  "sir_lysergium",
	},
	{
		User:     "itzkxtee",
		Chance:   0.2,
		Response: "cheesebert",
		Channel:  "sir_lysergium",
	},
}

var (
	trollRulesEnabled   = make(map[string]bool) // channel -> enabled/disabled
	trollRulesEnabledMu sync.RWMutex
)

func isTrollEnabled(channel string) bool {
	trollRulesEnabledMu.RLock()
	defer trollRulesEnabledMu.RUnlock()
	return trollRulesEnabled[channel] // disabled by default
}

func toggleTrollEnabled(channel string) bool {
	trollRulesEnabledMu.Lock()
	defer trollRulesEnabledMu.Unlock()
	next := !trollRulesEnabled[channel]
	trollRulesEnabled[channel] = next
	return next
}

const (
	zazaChance = 0.05

	bertcheckOnlineCooldown  = 69 * time.Second
	bertcheckOfflineCooldown = 10 * time.Minute
	goldenzazabertChannel    = "sir_lysergium"
	goldenzazabertName       = "goldenzazabert"
	goldenzazabertChance     = 1.0 / 20000.0

	// bertmasBertName is the seasonal December-only bert. Unlike
	// goldenzazabert it is a regular entry in a channel's bert log; it is just
	// skipped outside of December.
	bertmasBertName = "Bertmas"
)

// bertmasAvailable reports whether the Bertmas bert can be pulled. It works on
// every channel, but only during December.
func bertmasAvailable(now time.Time) bool {
	return now.Month() == time.December
}

// bertcheckCooldown picks the cooldown for the current stream state. Streams
// keep the fast chat-friendly cooldown; offline channels slow down so people
// cannot farm berts around the clock.
func bertcheckCooldown(live bool) time.Duration {
	if live {
		return bertcheckOnlineCooldown
	}
	return bertcheckOfflineCooldown
}

func init() {
	RegisterListener(bot.ListenerEntry{
		Name:        "bertcheck",
		Description: "Responds with a random bert",
		Cooldown:    bertcheckOnlineCooldown,
		CooldownFor: func(ctx bot.CommandContext) time.Duration {
			return bertcheckCooldown(services.IsChannelLive(ctx.Message.Channel))
		},
		Matcher: func(ctx bot.CommandContext) bool {
			// Only the exact single word, lowercase, and nothing else.
			return strings.TrimSpace(ctx.Message.Text) == "bertcheck"
		},
		OnCooldown: func(ctx bot.CommandContext, remaining time.Duration) {
			services.TwitchServiceInstance.Timeout(ctx.Message.Channel, ctx.Message.User.ID, 69, "overberting smh")
		},
		Handler: func(ctx bot.CommandContext) bool {
			available := services.BertServiceInstance.GetBerts(ctx.Message.Channel)

			allowGolden := goldenAllowed(ctx.Message.Channel)
			baseResponse := pickBertResponse(ctx.Message.User.Name, available, ctx.Message.Channel, allowGolden, time.Now())

			if baseResponse == "" {
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "No berts on this channel :(")
				return false
			}

			finalMessage := baseResponse

			var isZazaRoll bool = false
			var isZazaLRoll bool = false

			if rand.Float64() < zazaChance {
				finalMessage += " zaza"
				isZazaRoll = true
			}

			if rand.Float64() < zazaChance {
				finalMessage += " zazaL"
				isZazaLRoll = true
			}

			newTotal := services.BertServiceInstance.RegisterActivation(ctx.Message.Channel, ctx.Message.User.Name, baseResponse, isZazaRoll, isZazaLRoll, isZazaRoll && isZazaLRoll)

			if baseResponse == "BigBert" {
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "bigbert1")
				ctx.Client.Say(ctx.Message.Channel, "bigbert2"+strings.TrimPrefix(finalMessage, "BigBert"))
			} else {
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, finalMessage)
			}

			// global milestone, only non-Discord channels count towards the global total
			if newTotal%1000 == 0 && !services.IsDiscordChannel(ctx.Message.Channel) {
				displayName := ctx.Message.User.DisplayName
				if displayName == "" {
					displayName = ctx.Message.User.Name
				}
				ctx.Client.Say(ctx.Message.Channel, fmt.Sprintf("%s just checked the %dth global bert!", displayName, newTotal))
			}

			// lyser
			if ctx.Message.Channel == goldenzazabertChannel {
				// goldenzazabert things
				if strings.Contains(finalMessage, goldenzazabertName) {
					ctx.Client.Say(ctx.Message.Channel, fmt.Sprintf("oda %s got a %s oda !!! omg ur so cool BigDog oda", ctx.Message.User.DisplayName, finalMessage))
				}

				if strings.Contains(finalMessage, "Angine-de-Bertrine") {
					ctx.Client.Say(ctx.Message.Channel, "oda ADP oda")
				}
			}

			return true
		},
	})
	RegisterListener(bot.ListenerEntry{
		Name:        "bertcheckcheck",
		Description: "Responds with bertcheck",
		Cooldown:    69 * time.Second,
		Matcher: func(ctx bot.CommandContext) bool {
			msg := strings.ToLower(ctx.Message.Text)
			return !strings.HasPrefix(msg, "!") && strings.Contains(msg, "bertcheckcheck")
		},
		OnCooldown: func(ctx bot.CommandContext, remaining time.Duration) {
			services.TwitchServiceInstance.Timeout(ctx.Message.Channel, ctx.Message.User.ID, 69, "overberting^2 smh")
		},
		Handler: func(ctx bot.CommandContext) bool {
			ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "bertcheck")
			return true
		},
	})
	// Add/remove berts
	Register(bot.Command{
		Name:        "bertcheck",
		Description: "Add or remove berts used by 'bertcheck' on this channel.",
		Usage:       "!bertcheck <add|remove> <bert>",
		Permission:  bot.Moderator,
		Category:    bot.CategoryFun,
		Examples: []bot.CommandExample{
			{Input: "!bertcheck add bertnard", Output: "Added bertnard to the bert log"},
			{Input: "!bertcheck remove beert", Output: "Removed bertnard from the bert log"},
		},
		Handler: func(ctx bot.CommandContext) {
			args := strings.Fields(ctx.Message.Text)
			if len(args) < 3 {
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "Usage: !bertcheck <add|remove> <bert>")
				return
			}

			action, name := strings.ToLower(args[1]), args[2]

			switch action {
			case "add":
				services.BertServiceInstance.AddBert(ctx.Message.Channel, name)
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, fmt.Sprintf("Added %s to the bert log", name))
				emoteCount, err := services.SevenTVServiceInstance.Fetch(ctx.Message.Channel)
				if err != nil {
					log.Printf("[!bertcheck add] Failed to update emote set for %s: %s", ctx.Message.Channel, err)
				} else {
					log.Printf("[!bertcheck add] Updated emote set for %s: %d emotes", ctx.Message.Channel, emoteCount)
				}
			case "remove":
				if services.BertServiceInstance.RemoveBert(ctx.Message.Channel, name) {
					ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, fmt.Sprintf("Removed %s from the bert log", name))
					emoteCount, err := services.SevenTVServiceInstance.Fetch(ctx.Message.Channel)
					if err != nil {
						log.Printf("[!bertcheck remove] Failed to update emote set for %s: %s", ctx.Message.Channel, err)
					} else {
						log.Printf("[!bertcheck remove] Updated emote set for %s: %d emotes", ctx.Message.Channel, emoteCount)
					}
				} else {
					ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, fmt.Sprintf("Could not find %s in the bert log", name))
				}
			}
		},
	})

	Register(bot.Command{
		Name:        "bertstats",
		Description: "Shows bertcheck stats for any user.",
		Usage:       "!bertstats",
		Permission:  bot.All,
		Category:    bot.CategoryFun,
		Examples: []bot.CommandExample{
			{Input: "!bertstats", Output: "View all bert stats at " + bertStatsURL},
		},
		Handler: func(ctx bot.CommandContext) {
			target := bertStatsTarget(ctx.Message.Text, ctx.Message.User.Name)

			stats := services.BertServiceInstance.GetUserStats(ctx.Message.Channel, target)
			if stats.TotalBertchecks == 0 {
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, fmt.Sprintf("%s has never bertchecked smh based berters here: %s", target, bertStatsURL))
				return
			}

			ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, fmt.Sprintf(
				"%s: %d total berts. Most common: %s (%dx). %d/%d collected. %d berts by all chatters. View all bert stats at %s",
				target,
				stats.TotalBertchecks,
				stats.MostCommonBert,
				stats.MostCommonCount,
				stats.BertsCollectedOutOfAll,
				stats.TotalBerts,
				stats.ChannelTotalBertchecks,
				bertStatsURL,
			))
		},
	})

	RegisterListener(bot.ListenerEntry{
		Name:        "firsttimebert",
		Description: "Detects first time bert'ers",
		Handler: func(ctx bot.CommandContext) bool {
			if !ctx.Message.FirstMessage {
				return false
			}

			msg := strings.ToLower(ctx.Message.Text)
			matched := false

			// separate bertcheck test so we don't add 'bertcheck' to the list of berts
			if strings.Contains(msg, "bertcheck") {
				matched = true
			} else {
				availableBerts := services.BertServiceInstance.GetBerts(ctx.Message.Channel)
				for _, bert := range availableBerts {
					if strings.Contains(msg, strings.ToLower(bert)) {
						matched = true
						break
					}
				}
			}

			if matched {
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "firsttimeberter")
				return true
			}

			return false
		},
	})
	RegisterListener(bot.ListenerEntry{
		Name:        "snipebert",
		Description: "Detects snipe messages",
		Handler: func(ctx bot.CommandContext) bool {
			msg := strings.ToLower(ctx.Message.Text)
			if !strings.Contains(msg, "snip") {
				return false
			}
			snipeWords := []string{"sniped", "snipe", "sniper", "get sniped", "got sniped"}
			for _, word := range snipeWords {
				if strings.Contains(msg, word) {
					ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "AWPert")
					return true
				}
			}
			return false
		},
	})
	RegisterListener(bot.ListenerEntry{
		Name:        "!bertcheckcorrector",
		Description: "Corrects people who use !bertcheck instead of bertcheck",
		Handler: func(ctx bot.CommandContext) bool {
			msg := strings.ToLower(ctx.Message.Text)
			if msg == "!bertcheck" {
				// Only timeout on Twitch
				if ctx.Message.Platform == models.PlatformTwitch {
					services.TwitchServiceInstance.Timeout(ctx.Message.Channel, ctx.Message.User.ID, 1, "not using emote smh")
				}
				ctx.Client.Say(ctx.Message.Channel, "smh !bertcheck isn't a command")
				return true
			}
			return false
		},
	})

	Register(bot.Command{
		Name:        "rigbert",
		Description: "Toggle bertcheck rigged responses on/off for this channel.",
		Usage:       "!rigbert",
		Permission:  bot.Moderator,
		Category:    bot.CategoryFun,
		Examples: []bot.CommandExample{
			{Input: "!rigbert", Output: "bertcheck rigging enabled/disabled"},
		},
		Handler: func(ctx bot.CommandContext) {
			if toggleTrollEnabled(ctx.Message.Channel) {
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "bertcheck rigging has been enabled")
			} else {
				ctx.Client.Reply(ctx.Message.Channel, ctx.Message.ID, "bertcheck rigging has been disabled")
			}
		},
	})
}

// bertStatsTarget pulls the username out of a !bertstats message. Without an
// argument it falls back to the caller's own name. The leading "@" is optional
// so both "!bertstats some_user" and "!bertstats @some_user" work.
func bertStatsTarget(text, fallback string) string {
	args := strings.Fields(text)
	if len(args) < 2 {
		return strings.ToLower(fallback)
	}
	return strings.ToLower(strings.TrimPrefix(args[1], "@"))
}

// goldenAllowed reports whether a channel is eligible for the goldenzazabert
// roll. allowGolden passed to pickBertResponse already includes both the
// channel and live-state checks.
func goldenAllowed(channel string) bool {
	return channel == goldenzazabertChannel && services.IsChannelLive(channel)
}

func pickBertResponse(user string, availableBerts []string, channel string, allowGolden bool, now time.Time) string {
	// goldenzazabert - 1/20000 (0.005%) chance in sir_lysergium, but only while
	// the channel is live. Roll before troll rules so rigged responses do not
	// reduce the golden chance.
	if allowGolden && rand.Float64() < goldenzazabertChance {
		return goldenzazabertName
	}

	// we do a bit of trolling
	if isTrollEnabled(channel) {
		for _, rule := range trollRules {
			if user == rule.User && rand.Float64() < rule.Chance && rule.Channel == channel {
				return rule.Response
			}
		}
	}

	var filteredBerts []string
	for _, b := range availableBerts {
		if b == goldenzazabertName {
			continue
		}
		// Bertmas is only collectable in December, on any channel. The name is
		// matched case-insensitively so "bertmas" in the log works too.
		if strings.EqualFold(b, bertmasBertName) && !bertmasAvailable(now) {
			continue
		}
		filteredBerts = append(filteredBerts, b)
	}

	// Normal berts
	if len(filteredBerts) > 0 {
		return filteredBerts[rand.IntN(len(filteredBerts))]
	}

	return ""
}
