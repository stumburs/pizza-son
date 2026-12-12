package services

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"pizza-son/internal/config"
	"pizza-son/internal/models"
	"testing"
	"time"

	"github.com/ollama/ollama/api"
)

func writeOllamaTestConfig(t *testing.T) {
	t.Helper()

	t.Chdir(t.TempDir())

	if err := os.MkdirAll("prompts", 0o755); err != nil {
		t.Fatalf("create prompts dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join("prompts", "test.txt"), []byte("You are a test bot."), 0o644); err != nil {
		t.Fatalf("write prompt: %v", err)
	}
	configText := "[ollama]\nhost = \"http://ignored:11434\"\nmodel = \"test-model\"\nnum_predict = 42\nmax_history = 2\n"
	if err := os.WriteFile("config.toml", []byte(configText), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	config.Load("config.toml")
}

func testMessage(channel, text string) models.Message {
	return models.Message{
		Channel:  channel,
		Platform: models.PlatformDiscord,
		Text:     text,
		User: models.MessageUser{
			ID:          "123",
			Name:        "alice",
			DisplayName: "Alice",
		},
	}
}

func chatHandler(t *testing.T, reply string, onRequest func(api.ChatRequest)) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			t.Errorf("path = %q, want /api/chat", r.URL.Path)
		}

		var req api.ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if onRequest != nil {
			onRequest(req)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":   req.Model,
			"message": map[string]any{"role": "assistant", "content": reply},
			"done":    true,
		})
	}
}

func TestGenerateChatResponse(t *testing.T) {
	writeOllamaTestConfig(t)

	var requests []api.ChatRequest
	srv := httptest.NewServer(chatHandler(t, "hello there", func(req api.ChatRequest) {
		requests = append(requests, req)
	}))
	defer srv.Close()

	svc := newOllamaService(srv.URL)

	res, err := svc.GenerateChatResponse(testMessage("chan", "!test hi"), WithCommand("test"), WithPrompt("hi"))
	if err != nil {
		t.Fatalf("GenerateChatResponse: %v", err)
	}
	if res.Message.Content != "hello there" {
		t.Errorf("content = %q, want %q", res.Message.Content, "hello there")
	}
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}

	req := requests[0]
	if req.Model != "test-model" {
		t.Errorf("model = %q, want test-model", req.Model)
	}
	if req.Stream == nil || *req.Stream {
		t.Error("stream = true, want false")
	}
	if got := req.Options["num_predict"]; got != float64(42) {
		t.Errorf("num_predict = %v, want 42", got)
	}
	if len(req.Messages) != 2 {
		t.Fatalf("messages = %d, want system + user", len(req.Messages))
	}
	if req.Messages[0].Role != "system" || req.Messages[0].Content != "You are a test bot." {
		t.Errorf("system message = %#v", req.Messages[0])
	}
	if req.Messages[1].Role != "user" || req.Messages[1].Content != "Alice asked: hi" {
		t.Errorf("user message = %#v", req.Messages[1])
	}

	// A second exchange should include the stored first exchange.
	if _, err := svc.GenerateChatResponse(testMessage("chan", "!test again"), WithCommand("test"), WithPrompt("again")); err != nil {
		t.Fatalf("second GenerateChatResponse: %v", err)
	}
	if len(requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(requests))
	}
	second := requests[1].Messages
	// system + stored user + stored assistant + current user
	if len(second) != 4 {
		t.Fatalf("second request messages = %d, want 4: %#v", len(second), second)
	}
	if second[1].Content != "Alice asked: hi" || second[2].Content != "hello there" {
		t.Errorf("history not included: %#v", second)
	}
}

func TestGenerateChatResponseDoesNotHoldLockDuringInference(t *testing.T) {
	writeOllamaTestConfig(t)

	started := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"message":{"role":"assistant","content":"done"},"done":true}`)
	}))
	defer srv.Close()

	svc := newOllamaService(srv.URL)

	result := make(chan error, 1)
	go func() {
		_, err := svc.GenerateChatResponse(testMessage("chan", "!test hi"), WithCommand("test"))
		result <- err
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request never reached the server")
	}

	// These only touch in-memory state and must not wait for the generation.
	opsDone := make(chan struct{})
	go func() {
		svc.OnPrivateMessage(testMessage("other", "hello"))
		svc.GetRecentAmbient("other", 1)
		svc.Lobotomize("other")
		close(opsDone)
	}()

	select {
	case <-opsDone:
	case <-time.After(2 * time.Second):
		t.Fatal("service lock is held while waiting for Ollama")
	}

	close(release)
	if err := <-result; err != nil {
		t.Fatalf("GenerateChatResponse: %v", err)
	}
}

func TestLobotomizeDuringGenerationDoesNotRestoreContext(t *testing.T) {
	writeOllamaTestConfig(t)

	started := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"message":{"role":"assistant","content":"done"},"done":true}`)
	}))
	defer srv.Close()

	svc := newOllamaService(srv.URL)
	svc.OnPrivateMessage(testMessage("chan", "some chat"))

	result := make(chan error, 1)
	go func() {
		_, err := svc.GenerateChatResponse(testMessage("chan", "!test hi"), WithCommand("test"))
		result <- err
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request never reached the server")
	}

	svc.Lobotomize("chan")

	close(release)
	if err := <-result; err != nil {
		t.Fatalf("GenerateChatResponse: %v", err)
	}

	svc.mu.Lock()
	_, ok := svc.contexts["chan:test"]
	svc.mu.Unlock()
	if ok {
		t.Error("context was restored after lobotomize")
	}
	if got := svc.GetRecentAmbient("chan", 1); got != "(no recent chat)" {
		t.Errorf("ambient = %q, want it cleared", got)
	}
}

func TestGenerateResponseReturnsError(t *testing.T) {
	writeOllamaTestConfig(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"model exploded"}`)
	}))
	defer srv.Close()

	svc := newOllamaService(srv.URL)
	if _, err := svc.GenerateResponse("hi"); err == nil {
		t.Fatal("GenerateResponse returned nil error for a failed request")
	}
}

func TestGenerateResponse(t *testing.T) {
	writeOllamaTestConfig(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/generate" {
			t.Errorf("path = %q, want /api/generate", r.URL.Path)
		}
		var req api.GenerateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if req.Model != "test-model" || req.Prompt != "hi" {
			t.Errorf("request = %#v", req)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"response":"generated","done":true}`)
	}))
	defer srv.Close()

	svc := newOllamaService(srv.URL)
	got, err := svc.GenerateResponse("hi")
	if err != nil {
		t.Fatalf("GenerateResponse: %v", err)
	}
	if got != "generated" {
		t.Errorf("response = %q, want generated", got)
	}
}

func TestOllamaURL(t *testing.T) {
	tests := map[string]string{
		"":                         defaultOllamaHost,
		"localhost:11434":          "http://localhost:11434",
		"192.168.0.101:11434":      "http://192.168.0.101:11434",
		"http://ollama.local:1143": "http://ollama.local:1143",
	}
	for host, want := range tests {
		if got := ollamaURL(host).String(); got != want {
			t.Errorf("ollamaURL(%q) = %q, want %q", host, got, want)
		}
	}
}
