package commands

import (
	"testing"
	"time"
)

func TestBertcheckCooldownFollowsStreamState(t *testing.T) {
	if got := bertcheckCooldown(true); got != 69*time.Second {
		t.Errorf("live cooldown = %s, want 69s", got)
	}
	if got := bertcheckCooldown(false); got != 10*time.Minute {
		t.Errorf("offline cooldown = %s, want 10m", got)
	}
}

func TestBertStatsTarget(t *testing.T) {
	cases := []struct {
		text     string
		fallback string
		want     string
	}{
		{"!bertstats some_user", "caller", "some_user"},
		{"!bertstats @some_user", "caller", "some_user"},
		{"!bertstats @Some_User", "caller", "some_user"},
		{"!bertstats", "caller", "caller"},
		{"!bertstats   ", "caller", "caller"},
	}

	for _, tc := range cases {
		if got := bertStatsTarget(tc.text, tc.fallback); got != tc.want {
			t.Errorf("bertStatsTarget(%q, %q) = %q, want %q", tc.text, tc.fallback, got, tc.want)
		}
	}
}

func TestPickBertResponseGoldenOnlyWhenAllowed(t *testing.T) {
	available := []string{"beert", "goldenzazabert"}

	for i := 0; i < 200000; i++ {
		if got := pickBertResponse("someone", available, "sir_lysergium", false); got == "goldenzazabert" {
			t.Fatal("goldenzazabert was pulled while offline")
		}
	}
}

func TestPickBertResponseSkipsGoldenzazabertRecord(t *testing.T) {
	if got := pickBertResponse("someone", []string{"goldenzazabert"}, "sir_lysergium", false); got != "" {
		t.Errorf("response = %q, want no response when only goldenzazabert is available", got)
	}
}

func TestGoldenzazabertChanceIsOneInTwentyThousand(t *testing.T) {
	if want := 1.0 / 20000.0; goldenzazabertChance != want {
		t.Errorf("goldenzazabertChance = %v, want %v (1/20000)", goldenzazabertChance, want)
	}
}

func TestPickBertResponseCanReturnGoldenWhenAllowed(t *testing.T) {
	// 1,000,000 draws have ~50 expected golden hits, so missing all of them
	// would mean the golden path is gone rather than bad luck.
	for i := 0; i < 1_000_000; i++ {
		if got := pickBertResponse("someone", []string{"beert"}, "sir_lysergium", true); got == "goldenzazabert" {
			return
		}
	}
	t.Fatal("goldenzazabert was never pulled in 1,000,000 allowed draws")
}

func TestPickBertResponseGoldenOnlyOnSirLysergium(t *testing.T) {
	for i := 0; i < 200000; i++ {
		if got := pickBertResponse("someone", []string{"beert"}, "other_channel", true); got == "goldenzazabert" {
			t.Fatal("goldenzazabert was pulled on a channel other than sir_lysergium")
		}
	}
}
