package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"pizza-son/internal/bot"
	"pizza-son/internal/commands"
	"pizza-son/internal/config"
	"pizza-son/internal/importer"
	"pizza-son/internal/place"
	"pizza-son/internal/platform/discord"
	"pizza-son/internal/platform/fluxer"
	"pizza-son/internal/platform/twitch"
	"pizza-son/internal/services"
	"pizza-son/internal/storage"
	"pizza-son/internal/web"
	"strings"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		os.Exit(runMigrate(os.Args[2:]))
	}
	config.Load("config.toml")

	dbPath := ""
	if cfg := config.Current(); cfg != nil && cfg.Storage != nil {
		dbPath = strings.TrimSpace(cfg.Storage.Path)
	}
	if dbPath == "" {
		dbPath = strings.TrimSpace(os.Getenv("PIZZA_SON_DB"))
	}
	if dbPath == "" {
		dbPath = filepath.Join("data", "pizza-son.db")
	}

	legacyDir := "data"
	legacyExists := importer.LegacyDataExists(legacyDir)
	if legacyExists {
		if _, err := os.Stat(dbPath); os.IsNotExist(err) {
			log.Fatalf("[Storage] Legacy data found in %s but database %s does not exist. Run: %s",
				legacyDir, dbPath, importer.LegacyImportCommand(legacyDir, dbPath))
		} else if err != nil {
			log.Fatalf("[Storage] Failed to check database %s: %v", dbPath, err)
		}
	}
	db, err := storage.Open(dbPath)
	if err != nil {
		log.Fatalf("[Storage] Failed to open database %s: %v", dbPath, err)
	}
	defer db.Close()
	if legacyExists {
		completed, err := db.HasCompletedImport(context.Background())
		if err != nil {
			_ = db.Close()
			log.Fatalf("[Storage] Failed to check import status: %v", err)
		}
		if !completed {
			_ = db.Close()
			log.Fatalf("[Storage] Legacy data found in %s but database %s has no completed import. Run: %s",
				legacyDir, dbPath, importer.LegacyImportCommand(legacyDir, dbPath))
		}
	}

	place.SetRepository(db)
	web.SetVoteRepository(db)
	commands.SetSignupRepository(db)

	// Services
	services.NewTwitchService()
	services.NewOllamaService()
	services.NewMarkovService(db)
	services.NewAdaService(db)
	services.NewQuoteService(db)
	services.NewCurrencyService(db)
	services.NewRNNService()
	services.NewLoggerService(db)
	services.NewActivityService(db)
	services.NewStreamStatsService(db)
	services.NewChannelSettingsService(db)
	services.NewMudwrestleService(db)
	services.NewPredictionService()
	services.NewSevenTVService(db)
	services.NewNotificationService(db)
	services.NewCounterService(db)
	services.BertServiceInstance = services.NewBertService(db)
	services.NewTMKnowledgeService(db)
	services.NewRandomMapService(db)

	// Command registry
	registry := bot.NewRegistry(config.Get().Bot.Prefix)
	commands.SetRegistry(registry)

	// Twitch bot
	twitchBot := twitch.New(
		config.Get().Bot.Channels,
		registry,
	)

	services.TwitchServiceInstance.SetTokenRefreshCallback(func(newToken string) {
		twitchBot.Reconnect(newToken)
	})

	// Discord bot
	discordBot, err := discord.New(
		config.Get().Discord.Token,
		config.Get().Discord.Channels,
		registry,
	)
	if err != nil {
		log.Fatalf("[Main] Failed to initialize Discord bot: %v", err)
	}

	// Fluxer bots (one session per configured instance)
	fluxerBot, err := fluxer.New(config.Get().Fluxer.Instances, registry)
	if err != nil {
		log.Fatalf("[Main] Failed to initialize Fluxer bot: %v", err)
	}

	// Web panel (Twitch OAuth control panel) - must be before server start
	web.NewPanelService(func(channel, message string) {
		twitchBot.Say(channel, message)
	})

	// bertstats
	addr := os.Getenv("PIZZA_SON_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	webServer := web.NewWebService(addr)
	webServer.Start()

	// STT stream listening (disabled by default)
	services.NewSTTService(func(channel, message string) {
		twitchBot.Say(channel, message)
	})

	// Run twitch in background
	go func() {
		for {
			if err := twitchBot.Start(); err != nil {
				log.Println("[Twitch] Disconnected:", err)
			}
			time.Sleep(2 * time.Second)
		}
	}()

	// Run Discord in background
	go func() {
		if err := discordBot.Start(); err != nil {
			log.Fatalf("[Discord] Failed to start: %v", err)
		}
	}()

	// Run Fluxer instances in background
	fluxerBot.Start()

	// Graceful shutdown
	sc := make(chan os.Signal, 1)
	signal.Notify(sc, syscall.SIGINT, syscall.SIGTERM)
	<-sc

	log.Println("Shutting down...")
	discordBot.Stop()
	fluxerBot.Stop()
	services.ActivityServiceInstance.Close()
	services.LoggerServiceInstance.Close()
}
