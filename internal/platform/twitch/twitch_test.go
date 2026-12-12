package twitch

import (
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"
)

func utf16Length(s string) int {
	return len(utf16.Encode([]rune(s)))
}

func TestTrimToTwitchLimitKeepsMessagesThatFit(t *testing.T) {
	messages := []string{
		"hello",
		"",
		strings.Repeat("a", maxMessageLength),
	}

	for _, message := range messages {
		if got := trimToTwitchLimit(message); got != message {
			t.Errorf("trimToTwitchLimit(%d chars) changed a message that fits", len(message))
		}
	}
}

func TestTrimToTwitchLimitTruncatesLongMessages(t *testing.T) {
	message := strings.Repeat("a", maxMessageLength+100)
	got := trimToTwitchLimit(message)

	if units := utf16Length(got); units > maxMessageLength {
		t.Errorf("result is %d UTF-16 units, want at most %d", units, maxMessageLength)
	}
	want := strings.Repeat("a", maxMessageLength-1) + truncationSuffix
	if got != want {
		t.Errorf("result = %q, want %q", got, want)
	}
}

func TestTrimToTwitchLimitTrimsTrailingWhitespace(t *testing.T) {
	message := strings.Repeat("a", 490) + strings.Repeat(" ", 20) + strings.Repeat("b", 20)
	got := trimToTwitchLimit(message)

	want := strings.Repeat("a", 490) + truncationSuffix
	if got != want {
		t.Errorf("result = %q, want %q", got, want)
	}
	if units := utf16Length(got); units > maxMessageLength {
		t.Errorf("result is %d UTF-16 units, want at most %d", units, maxMessageLength)
	}
}

func TestTrimToTwitchLimitHandlesMultibyteText(t *testing.T) {
	message := strings.Repeat("ж", maxMessageLength+50) // one UTF-16 unit each
	got := trimToTwitchLimit(message)

	if units := utf16Length(got); units > maxMessageLength {
		t.Errorf("result is %d UTF-16 units, want at most %d", units, maxMessageLength)
	}
	want := strings.Repeat("ж", maxMessageLength-1) + truncationSuffix
	if got != want {
		t.Errorf("result = %q, want %q", got, want)
	}
}

func TestTrimToTwitchLimitHandlesNonBMPCharacters(t *testing.T) {
	message := strings.Repeat("😀", 400) // two UTF-16 units each
	got := trimToTwitchLimit(message)

	if units := utf16Length(got); units > maxMessageLength {
		t.Errorf("result is %d UTF-16 units, want at most %d", units, maxMessageLength)
	}
	if !utf8.ValidString(got) {
		t.Error("result is not valid UTF-8")
	}
	if !strings.HasSuffix(got, truncationSuffix) {
		t.Errorf("result does not end with %q", truncationSuffix)
	}
	// 249 emoji * 2 units + 1 for the suffix = 499, the largest value that
	// fits within the 500 unit limit.
	want := strings.Repeat("😀", 249) + truncationSuffix
	if got != want {
		t.Errorf("result = %q, want %q", got, want)
	}
}
