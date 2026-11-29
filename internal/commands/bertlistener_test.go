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
	now := time.Now()

	for i := 0; i < 200000; i++ {
		if got := pickBertResponse("someone", available, "sir_lysergium", false, now); got == "goldenzazabert" {
			t.Fatal("goldenzazabert was pulled while offline")
		}
	}
}

func TestPickBertResponseSkipsGoldenzazabertRecord(t *testing.T) {
	if got := pickBertResponse("someone", []string{"goldenzazabert"}, "sir_lysergium", false, time.Now()); got != "" {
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
	now := time.Now()
	for i := 0; i < 1_000_000; i++ {
		if got := pickBertResponse("someone", []string{"beert"}, "sir_lysergium", true, now); got == "goldenzazabert" {
			return
		}
	}
	t.Fatal("goldenzazabert was never pulled in 1,000,000 allowed draws")
}

func TestPickBertResponseGoldenOnlyOnSirLysergium(t *testing.T) {
	now := time.Now()
	for i := 0; i < 200000; i++ {
		if got := pickBertResponse("someone", []string{"beert"}, "other_channel", true, now); got == "goldenzazabert" {
			t.Fatal("goldenzazabert was pulled on a channel other than sir_lysergium")
		}
	}
}

func TestBertmasAvailableOnlyInDecember(t *testing.T) {
	if !bertmasAvailable(time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)) {
		t.Error("bertmasAvailable(December) = false, want true")
	}
	for _, month := range []time.Month{time.January, time.November} {
		if bertmasAvailable(time.Date(2026, month, 15, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("bertmasAvailable(%s) = true, want false", month)
		}
	}
}

func TestPickBertResponseCanReturnBertmasInDecember(t *testing.T) {
	december := time.Date(2026, time.December, 24, 12, 0, 0, 0, time.UTC)
	available := []string{"beert", bertmasBertName}

	seen := false
	for i := 0; i < 10000; i++ {
		switch got := pickBertResponse("someone", available, "some_channel", false, december); got {
		case bertmasBertName:
			seen = true
		case "beert":
		default:
			t.Fatalf("unexpected response %q", got)
		}
	}
	if !seen {
		t.Fatal("Bertmas was never pulled in December")
	}
}

func TestPickBertResponseSkipsBertmasOutsideDecember(t *testing.T) {
	for _, month := range []time.Month{time.January, time.June, time.November} {
		now := time.Date(2026, month, 15, 12, 0, 0, 0, time.UTC)
		for i := 0; i < 10000; i++ {
			if got := pickBertResponse("someone", []string{"beert", bertmasBertName}, "some_channel", false, now); got != "beert" {
				t.Fatalf("%s: response = %q, want only beert", month, got)
			}
		}
	}

	now := time.Date(2026, time.July, 1, 12, 0, 0, 0, time.UTC)
	if got := pickBertResponse("someone", []string{bertmasBertName}, "some_channel", false, now); got != "" {
		t.Errorf("response = %q, want no response when only Bertmas is available outside December", got)
	}
}

func TestPickBertResponseBertmasIsCaseInsensitive(t *testing.T) {
	december := time.Date(2026, time.December, 24, 12, 0, 0, 0, time.UTC)
	july := time.Date(2026, time.July, 1, 12, 0, 0, 0, time.UTC)

	for _, spelling := range []string{"Bertmas", "bertmas", "BERTMAS"} {
		seen := false
		for i := 0; i < 10000; i++ {
			if got := pickBertResponse("someone", []string{spelling}, "some_channel", false, december); got == spelling {
				seen = true
			}
		}
		if !seen {
			t.Errorf("%q was never pulled in December", spelling)
		}

		for i := 0; i < 10000; i++ {
			if got := pickBertResponse("someone", []string{spelling}, "some_channel", false, july); got != "" {
				t.Fatalf("%q: response = %q outside December, want none", spelling, got)
			}
		}
	}
}
