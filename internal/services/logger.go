package services

import (
	"context"
	"log"
	"pizza-son/internal/models"
	"pizza-son/internal/storage"
	"sync"
	"time"
)

type ChatLogRepository interface {
	InsertChatLog(ctx context.Context, entry storage.ChatLogEntry) error
}

type LoggerService struct {
	mu   sync.Mutex
	repo ChatLogRepository
}

var LoggerServiceInstance *LoggerService

func NewLoggerService(repos ...ChatLogRepository) {
	var repo ChatLogRepository
	if len(repos) > 0 {
		repo = repos[0]
	}
	LoggerServiceInstance = &LoggerService{repo: repo}
	log.Println("[Logger] Service initialized")
}

func (s *LoggerService) Log(msg models.Message) {
	if s == nil || s.repo == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	platform := string(msg.Platform)
	channel := msg.Channel
	if platform == "" {
		platform = storage.PlatformForChannel(channel)
	}
	entry := storage.ChatLogEntry{
		Platform:    platform,
		Channel:     channel,
		Username:    msg.User.Name,
		Message:     msg.Text,
		TimestampMs: time.Now().UnixMilli(),
		FirstMsg:    msg.FirstMessage,
		Subscriber:  msg.User.IsSubscriber,
		VIP:         msg.User.IsVIP,
		Mod:         msg.User.IsMod,
		Broadcaster: msg.User.IsBroadcaster,
	}
	if err := s.repo.InsertChatLog(context.Background(), entry); err != nil {
		log.Printf("[Logger] Failed to write log entry: %v", err)
	}
}

func (s *LoggerService) Close() {}
