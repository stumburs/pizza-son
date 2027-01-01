package services

import (
	"bytes"
	"context"
	"encoding/gob"
	"log"
	"pizza-son/internal/config"
	"pizza-son/internal/storage"
	"sync"
	"time"

	"github.com/stumburs/mgo"
)

type MarkovRepository interface {
	LoadMarkovNgrams(ctx context.Context, platform, channel string) ([]byte, bool, error)
	SaveMarkovNgrams(ctx context.Context, platform, channel string, data []byte, updatedAtS int64) error
}

type MarkovService struct {
	mu            sync.Mutex
	repo          MarkovRepository
	generators    map[string]*mgo.MarkovGenerator
	messageCounts map[string]int
}

var MarkovServiceInstance *MarkovService

func NewMarkovService(repos ...MarkovRepository) {
	var repo MarkovRepository
	if len(repos) > 0 {
		repo = repos[0]
	}
	MarkovServiceInstance = &MarkovService{
		repo:          repo,
		generators:    make(map[string]*mgo.MarkovGenerator),
		messageCounts: make(map[string]int),
	}
}

func (s *MarkovService) getOrCreate(channel string) *mgo.MarkovGenerator {
	if g, ok := s.generators[channel]; ok {
		return g
	}
	g := mgo.NewMarkovGenerator()
	if s.repo != nil {
		data, ok, err := s.repo.LoadMarkovNgrams(context.Background(), storage.PlatformForChannel(channel), channel)
		if err != nil {
			log.Printf("[Markov] Failed to load ngrams for channel %s: %v", channel, err)
		} else if ok && len(data) > 0 {
			var ngrams mgo.Ngram
			if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&ngrams); err != nil {
				log.Printf("[Markov] Failed to decode ngrams for channel %s: %v", channel, err)
			} else {
				g.Ngrams = ngrams
				log.Printf("[Markov] Loaded ngrams for channel %s from database", channel)
			}
		}
	}
	s.generators[channel] = g
	return g
}

func (s *MarkovService) save(channel string, g *mgo.MarkovGenerator) {
	if s.repo == nil {
		return
	}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(g.Ngrams); err != nil {
		log.Printf("[Markov] Failed to encode ngrams for channel %s: %v", channel, err)
		return
	}
	if err := s.repo.SaveMarkovNgrams(context.Background(), storage.PlatformForChannel(channel), channel, buf.Bytes(), time.Now().Unix()); err != nil {
		log.Printf("[Markov] Failed to save ngrams for channel %s: %v", channel, err)
	}
}

func (s *MarkovService) Learn(channel, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	g := s.getOrCreate(channel)
	g.SourceText = text
	g.BuildNgrams(mgo.SplitByNCharacters, 4)
	s.messageCounts[channel]++

	interval := config.Get().Markov.AutosaveInterval
	if interval > 0 && s.messageCounts[channel]%interval == 0 {
		s.save(channel, g)
		log.Printf("[Markov] Saved ngrams for channel %s (%d messages)", channel, s.messageCounts[channel])
	}
}

func (s *MarkovService) Generate(channel string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	g := s.getOrCreate(channel)

	if len(g.Ngrams) == 0 {
		return ""
	}

	return g.GenerateText(config.Get().Markov.LengthToGenerate)
}
