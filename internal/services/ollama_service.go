package services

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"pizza-son/internal/config"
	"pizza-son/internal/models"
	"strings"
	"sync"

	"github.com/ollama/ollama/api"
)

const (
	// defaultOllamaHost matches the address Ollama listens on by default.
	defaultOllamaHost = "http://localhost:11434"

	// maxAmbientMessages is how many chat messages are kept per channel as
	// ambient context for the LLM.
	maxAmbientMessages = 40

	// defaultMaxHistory is the fallback number of exchanges kept per
	// channel/command when max_history is not configured.
	defaultMaxHistory = 80
)

// nonStreaming is used for every request because the bot wants complete
// responses rather than incremental chunks.
var nonStreaming = false

type chatOptions struct {
	prompt    string
	command   string
	model     string
	stateless bool
}

type ChatOption func(*chatOptions)

func WithPrompt(p string) ChatOption {
	return func(o *chatOptions) { o.prompt = p }
}

func WithCommand(name string) ChatOption {
	return func(o *chatOptions) { o.command = name }
}

func WithModel(m string) ChatOption {
	return func(o *chatOptions) { o.model = m }
}

// WithoutHistory disables both the stored conversation and the ambient chat
// context. The response is generated from the system prompt and current prompt
// only, and the exchange is not saved.
func WithoutHistory() ChatOption {
	return func(o *chatOptions) { o.stateless = true }
}

type promptContext struct {
	template string        // raw system prompt with {{placeholders}}
	messages []api.Message // history for this context
}

type OllamaService struct {
	client *api.Client

	mu       sync.Mutex
	ambient  map[string][]api.Message  // channel -> chat messages
	contexts map[string]*promptContext // "channel:command" -> prompt context
}

var OllamaServiceInstance *OllamaService

func NewOllamaService() {
	OllamaServiceInstance = newOllamaService(config.Get().Ollama.Host)
}

func newOllamaService(host string) *OllamaService {
	return &OllamaService{
		client:   api.NewClient(ollamaURL(host), http.DefaultClient),
		ambient:  make(map[string][]api.Message),
		contexts: make(map[string]*promptContext),
	}
}

// ollamaURL normalizes the configured host. Like the Ollama CLI, a host
// without a scheme is accepted, so "192.168.0.101:11434" works as expected.
func ollamaURL(host string) *url.URL {
	host = strings.TrimSpace(host)
	if host == "" {
		host = defaultOllamaHost
	}
	if !strings.Contains(host, "://") {
		host = "http://" + host
	}

	u, err := url.Parse(host)
	if err != nil {
		log.Printf("[Ollama] Invalid host %q: %v; falling back to %s", host, err, defaultOllamaHost)
		u, _ = url.Parse(defaultOllamaHost)
	}
	return u
}

// OnPrivateMessage records a chat message as ambient context for the LLM. It
// only touches in-memory state, so callers may invoke it from any goroutine.
func (s *OllamaService) OnPrivateMessage(msg models.Message) {
	if s == nil {
		return
	}

	entry := api.Message{
		Role:    "user",
		Content: fmt.Sprintf("%s chatted: %s", msg.User.DisplayName, msg.Text),
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	ambient := append(s.ambient[msg.Channel], entry)
	if len(ambient) > maxAmbientMessages {
		ambient = append([]api.Message(nil), ambient[len(ambient)-maxAmbientMessages:]...)
	}
	s.ambient[msg.Channel] = ambient
}

// GenerateChatResponse builds the conversation for a message and asks Ollama
// for a reply. It returns the complete response.
//
// The service lock is only held while reading or writing its maps. Prompt file
// I/O and the model request itself happen without the lock so that one slow
// generation does not block other channels.
func (s *OllamaService) GenerateChatResponse(msg models.Message, opts ...ChatOption) (*api.ChatResponse, error) {
	if s == nil || s.client == nil {
		return nil, fmt.Errorf("ollama service is not initialized")
	}

	cfg := chatOptions{
		model: config.Get().Ollama.Model,
	}
	for _, opt := range opts {
		opt(&cfg)
	}

	command := cfg.command
	if command == "" {
		command = ExtractCommand(msg.Text)
	}

	// Snapshot everything needed for this request while holding the lock.
	contextKey := msg.Channel + ":" + command
	s.mu.Lock()
	pc, contextExists := s.contexts[contextKey]
	template := ""
	var history []api.Message
	if contextExists {
		template = pc.template
		history = append([]api.Message(nil), pc.messages...)
	}
	ambient := append([]api.Message(nil), s.ambient[msg.Channel]...)
	s.mu.Unlock()

	if !contextExists {
		template = s.GetPromptByCommand(command)
		if !cfg.stateless {
			s.mu.Lock()
			// Another request may have created the context while the prompt
			// file was being read, so prefer the existing one.
			if existing, ok := s.contexts[contextKey]; ok {
				template = existing.template
				history = append([]api.Message(nil), existing.messages...)
			} else {
				s.contexts[contextKey] = &promptContext{template: template}
			}
			s.mu.Unlock()
		}
	}

	// Build messages: [system] + [ambient] + [context history] + [current prompt].
	chatMsgs := make([]api.Message, 0, len(ambient)+len(history)+2)
	if filled := strings.TrimSpace(FillPlaceholders(msg, template)); filled != "" {
		chatMsgs = append(chatMsgs, api.Message{Role: "system", Content: filled})
	}
	if !cfg.stateless {
		chatMsgs = append(chatMsgs, ambient...)
		chatMsgs = append(chatMsgs, history...)
	}

	currentMsg := api.Message{
		Role:    "user",
		Content: fmt.Sprintf("%s asked: %s", msg.User.DisplayName, cfg.prompt),
	}
	chatMsgs = append(chatMsgs, currentMsg)

	req := &api.ChatRequest{
		Model:    cfg.model,
		Messages: chatMsgs,
		Stream:   &nonStreaming,
	}
	if np := config.Get().Ollama.NumPredict; np != nil {
		req.Options = map[string]any{"num_predict": *np}
	}

	res, err := s.chat(context.Background(), req)
	if err != nil {
		return nil, err
	}

	// Store the exchange unless the context was cleared while generating (for
	// example by !lobotomize). Not resurrecting a deleted context keeps the
	// command's promise that memory is gone.
	if !cfg.stateless {
		s.mu.Lock()
		if pc, ok := s.contexts[contextKey]; ok {
			pc.messages = append(pc.messages, currentMsg, res.Message)

			maxHistory := config.Get().Ollama.MaxHistory
			if maxHistory <= 0 {
				maxHistory = defaultMaxHistory
			}
			maxStored := maxHistory * 2
			if len(pc.messages) > maxStored {
				pc.messages = append([]api.Message(nil), pc.messages[len(pc.messages)-maxStored:]...)
			}
		}
		s.mu.Unlock()
	}

	return res, nil
}

// GenerateResponse asks Ollama to complete a single prompt. Unlike the old
// implementation, a failed request is reported to the caller instead of
// panicking and taking the bot down.
func (s *OllamaService) GenerateResponse(prompt string) (string, error) {
	if s == nil || s.client == nil {
		return "", fmt.Errorf("ollama service is not initialized")
	}

	req := &api.GenerateRequest{
		Model:  config.Get().Ollama.Model,
		Prompt: prompt,
		Stream: &nonStreaming,
	}
	return s.generate(context.Background(), req)
}

func (s *OllamaService) chat(ctx context.Context, req *api.ChatRequest) (*api.ChatResponse, error) {
	var (
		last    api.ChatResponse
		content strings.Builder
		got     bool
	)

	err := s.client.Chat(ctx, req, func(res api.ChatResponse) error {
		last = res
		content.WriteString(res.Message.Content)
		got = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !got {
		return nil, fmt.Errorf("ollama returned no chat response")
	}

	last.Message.Content = content.String()
	return &last, nil
}

func (s *OllamaService) generate(ctx context.Context, req *api.GenerateRequest) (string, error) {
	var (
		content strings.Builder
		got     bool
	)

	err := s.client.Generate(ctx, req, func(res api.GenerateResponse) error {
		content.WriteString(res.Response)
		got = true
		return nil
	})
	if err != nil {
		return "", err
	}
	if !got {
		return "", fmt.Errorf("ollama returned no generate response")
	}

	return content.String(), nil
}

func (s *OllamaService) Lobotomize(channel string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.ambient, channel)

	prefix := channel + ":"
	for key := range s.contexts {
		if strings.HasPrefix(key, prefix) {
			delete(s.contexts, key)
		}
	}
	log.Println("[Ollama] Lobotomized", channel)
}

func (s *OllamaService) GetRecentAmbient(channel string, count int) string {
	s.mu.Lock()
	msgs := s.ambient[channel]
	start := 0
	if count > 0 && len(msgs) > count {
		start = len(msgs) - count
	}
	recent := append([]api.Message(nil), msgs[start:]...)
	s.mu.Unlock()

	if len(recent) == 0 {
		return "(no recent chat)"
	}

	lines := make([]string, 0, len(recent))
	for _, m := range recent {
		if m.Content != "" {
			lines = append(lines, m.Content)
		}
	}
	return strings.Join(lines, "\n")
}

func (s *OllamaService) GetPromptByCommand(command string) string {
	command = strings.TrimPrefix(command, "!")

	promptFile := filepath.Join("prompts", command+".txt")

	content, err := os.ReadFile(promptFile)
	if err != nil {
		log.Printf("[Ollama] Failed to load prompt for command %s: %v", command, err)
		content, _ = os.ReadFile("prompts/llm.txt")
	}

	return string(content)
}

func ExtractCommand(message string) string {
	parts := strings.Fields(message)
	if len(parts) == 0 {
		return ""
	}

	first := parts[0]

	if first == "!speak" {
		if len(parts) > 1 {
			return parts[1]
		}
		return ""
	}

	if after, ok := strings.CutPrefix(first, "!"); ok {
		return after
	}

	return ""
}
