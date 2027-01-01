package services

import (
	"context"
	"log"
	"maps"
	"pizza-son/internal/storage"
	"slices"
	"strings"
	"sync"
)

type ToggleSnapshot struct {
	DisabledCommands  map[string]bool `json:"disabled_commands"`
	DisabledListeners map[string]bool `json:"disabled_listeners"`
}

type ChannelSettings struct {
	DisabledCommands  map[string]bool `json:"disabled_commands"`
	DisabledListeners map[string]bool `json:"disabled_listeners"`
	ToggleOffSnapshot *ToggleSnapshot `json:"toggle_off_snapshot,omitempty"`
}

type ChannelSettingsRepository interface {
	LoadAllChannelSettings(ctx context.Context) ([]storage.ChannelSettingsState, error)
	ReplaceChannelSettings(ctx context.Context, state storage.ChannelSettingsState) error
}

type ChannelSettingsService struct {
	mu       sync.RWMutex
	repo     ChannelSettingsRepository
	settings map[string]*ChannelSettings // key - channel name
}

var ChannelSettingsInstance *ChannelSettingsService

func NewChannelSettingsService(repos ...ChannelSettingsRepository) {
	var repo ChannelSettingsRepository
	if len(repos) > 0 {
		repo = repos[0]
	}
	svc := &ChannelSettingsService{
		repo:     repo,
		settings: make(map[string]*ChannelSettings),
	}
	if repo != nil {
		states, err := repo.LoadAllChannelSettings(context.Background())
		if err != nil {
			log.Println("[ChannelSettings] Failed to load:", err)
		} else {
			for _, state := range states {
				cs := &ChannelSettings{
					DisabledCommands:  copyBoolMap(state.DisabledCommands),
					DisabledListeners: copyBoolMap(state.DisabledListeners),
				}
				if state.HasToggleSnapshot {
					cs.ToggleOffSnapshot = &ToggleSnapshot{
						DisabledCommands:  copyBoolMap(state.SnapshotCommands),
						DisabledListeners: copyBoolMap(state.SnapshotListeners),
					}
				}
				svc.settings[state.Channel] = cs
			}
			log.Printf("[ChannelSettings] Loaded settings for %d channels", len(svc.settings))
		}
	}
	ChannelSettingsInstance = svc
	log.Println("[ChannelSettings] Service initialized")
}

func copyBoolMap(src map[string]bool) map[string]bool {
	out := make(map[string]bool, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func (s *ChannelSettingsService) save(channel string) {
	if s.repo == nil {
		return
	}
	cs := s.settings[channel]
	if cs == nil {
		return
	}
	state := storage.ChannelSettingsState{
		Platform:          storage.PlatformForChannel(channel),
		Channel:           channel,
		DisabledCommands:  copyBoolMap(cs.DisabledCommands),
		DisabledListeners: copyBoolMap(cs.DisabledListeners),
	}
	if snap := cs.ToggleOffSnapshot; snap != nil {
		state.HasToggleSnapshot = true
		state.SnapshotCommands = copyBoolMap(snap.DisabledCommands)
		state.SnapshotListeners = copyBoolMap(snap.DisabledListeners)
	}
	if err := s.repo.ReplaceChannelSettings(context.Background(), state); err != nil {
		log.Println("[ChannelSettings] Failed to save:", err)
	}
}

func (s *ChannelSettingsService) getOrCreate(channel string) *ChannelSettings {
	if _, ok := s.settings[channel]; !ok {
		s.settings[channel] = &ChannelSettings{
			DisabledCommands:  make(map[string]bool),
			DisabledListeners: make(map[string]bool),
		}
	}
	cs := s.settings[channel]
	if cs.DisabledCommands == nil {
		cs.DisabledCommands = make(map[string]bool)
	}
	if cs.DisabledListeners == nil {
		cs.DisabledListeners = make(map[string]bool)
	}
	return cs
}

// Commands
func (s *ChannelSettingsService) IsCommandEnabled(channel, command string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cs, ok := s.settings[channel]
	if !ok {
		return true
	}
	return !cs.DisabledCommands[strings.ToLower(command)]
}

func (s *ChannelSettingsService) EnableCommand(channel, command string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.getOrCreate(channel).DisabledCommands, strings.ToLower(command))
	s.save(channel)
}

func (s *ChannelSettingsService) DisableCommand(channel, command string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.getOrCreate(channel).DisabledCommands[strings.ToLower(command)] = true
	s.save(channel)
}

func (s *ChannelSettingsService) ListDisabledCommands(channel string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cs, ok := s.settings[channel]
	if !ok {
		return []string{}
	}
	return listDisabled(cs.DisabledCommands)
}

// Listeners
func (s *ChannelSettingsService) IsListenerEnabled(channel, listener string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cs, ok := s.settings[channel]
	if !ok {
		return true
	}
	return !cs.DisabledListeners[strings.ToLower(listener)]
}

func (s *ChannelSettingsService) EnableListener(channel, listener string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.getOrCreate(channel).DisabledListeners, strings.ToLower(listener))
	s.save(channel)
}

func (s *ChannelSettingsService) DisableListener(channel, listener string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.getOrCreate(channel).DisabledListeners[strings.ToLower(listener)] = true
	s.save(channel)
}

func (s *ChannelSettingsService) ListDisabledListeners(channel string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cs, ok := s.settings[channel]
	if !ok {
		return []string{}
	}
	return listDisabled(cs.DisabledListeners)
}

// Bulk
func (s *ChannelSettingsService) DisableAll(channel string, commands, listeners []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cs := s.getOrCreate(channel)
	if cs.ToggleOffSnapshot == nil {
		cs.ToggleOffSnapshot = &ToggleSnapshot{
			DisabledCommands:  maps.Clone(cs.DisabledCommands),
			DisabledListeners: maps.Clone(cs.DisabledListeners),
		}
	}
	for _, name := range commands {
		cs.DisabledCommands[strings.ToLower(name)] = true
	}
	for _, name := range listeners {
		cs.DisabledListeners[strings.ToLower(name)] = true
	}
	s.save(channel)
}

// EnableAll restores the state captured by DisableAll, returning true if a
// snapshot was restored. If there is no snapshot it enables everything.
func (s *ChannelSettingsService) EnableAll(channel string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cs := s.getOrCreate(channel)
	if snap := cs.ToggleOffSnapshot; snap != nil {
		cs.DisabledCommands = snap.DisabledCommands
		cs.DisabledListeners = snap.DisabledListeners
		cs.ToggleOffSnapshot = nil
		s.save(channel)
		return true
	}
	clear(cs.DisabledCommands)
	clear(cs.DisabledListeners)
	s.save(channel)
	return false
}

// Shared
func listDisabled(m map[string]bool) []string {
	if m == nil {
		return []string{}
	}
	disabled := make([]string, 0, len(m))
	for name, isDisabled := range m {
		if isDisabled {
			disabled = append(disabled, name)
		}
	}
	slices.Sort(disabled)
	return disabled
}
