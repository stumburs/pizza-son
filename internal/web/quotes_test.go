package web

import (
	"pizza-son/internal/services"
	"strings"
	"testing"
	"time"
)

func TestBuildQuotesResponseRendersEmotes(t *testing.T) {
	quotes := map[string][]services.Quote{
		"beta": {
			{Text: "beta one", AddedBy: "someone", CreatedAt: "2026-03-01"},
			{Text: "beta two", AddedBy: "someone else", CreatedAt: "2026-03-02"},
		},
		"alpha": {
			{Text: "hello wideVIBE <script>alert(1)</script>", AddedBy: "pizza_tm", CreatedAt: "2026-03-01"},
			{Text: "xwideVIBEx should stay text", AddedBy: "pizza_tm", CreatedAt: "2026-03-03"},
			{Text: "wideVIBE", AddedBy: "pizza_son", CreatedAt: "2026-03-04"},
		},
		"1543683538598232064": {
			{Text: "should not be public", AddedBy: "discord", CreatedAt: "2026-03-01"},
		},
	}
	emotes := map[string][]services.SevenTVEmote{
		"alpha": {{Name: "wideVIBE", ID: "01G1GXCR380004YN3NKDRR9QHD"}},
	}

	response := buildQuotesResponse(quotes, emotes, time.Now())

	if response.Total != 5 {
		t.Fatalf("total = %d, want 5", response.Total)
	}
	if len(response.Channels) != 2 {
		t.Fatalf("channels = %d, want 2 (discord excluded)", len(response.Channels))
	}
	for _, channel := range response.Channels {
		if services.IsDiscordChannel(channel.Name) {
			t.Errorf("discord channel %q was included", channel.Name)
		}
	}
	if response.Channels[0].Name != "alpha" || response.Channels[1].Name != "beta" {
		t.Fatalf("channel order = %s, %s; want alpha, beta", response.Channels[0].Name, response.Channels[1].Name)
	}
	if response.Channels[0].Count != 3 || response.Channels[1].Count != 2 {
		t.Errorf("counts = %d, %d; want 3, 2", response.Channels[0].Count, response.Channels[1].Count)
	}

	alpha := response.Channels[0]
	if alpha.Quotes[0].Number != 1 || alpha.Quotes[2].Number != 3 {
		t.Errorf("quote numbers = %d, %d; want 1, 3", alpha.Quotes[0].Number, alpha.Quotes[2].Number)
	}

	first := alpha.Quotes[0].HTML
	if !strings.Contains(first, `src="https://cdn.7tv.app/emote/01G1GXCR380004YN3NKDRR9QHD/2x.webp"`) {
		t.Errorf("emote was not rendered: %s", first)
	}
	if strings.Contains(first, "<script>") {
		t.Errorf("quote HTML was not escaped: %s", first)
	}
	if !strings.Contains(first, "&lt;script&gt;") {
		t.Errorf("escaped script missing: %s", first)
	}
	if got := alpha.Quotes[1].HTML; strings.Contains(got, "<img") {
		t.Errorf("partial word was replaced: %s", got)
	}
	if got := alpha.Quotes[2].HTML; !strings.Contains(got, "<img") {
		t.Errorf("standalone emote was not replaced: %s", got)
	}
}

func TestBuildQuotesResponseEmpty(t *testing.T) {
	response := buildQuotesResponse(nil, nil, time.Now())
	if response.Total != 0 || len(response.Channels) != 0 {
		t.Errorf("response = %#v, want empty", response)
	}
	if response.Channels == nil {
		t.Error("channels should be an empty slice, not nil")
	}
}

func TestRenderQuoteHTMLMatchesLongestEmote(t *testing.T) {
	emotes := []services.SevenTVEmote{
		{Name: "BLA", ID: "short"},
		{Name: "BLALOO", ID: "long"},
	}
	got := renderQuoteHTML("BLALOO", emotes)
	if !strings.Contains(got, "/long/") {
		t.Errorf("longest emote was not used: %s", got)
	}
}
