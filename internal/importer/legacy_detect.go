package importer

import (
	"os"
	"path/filepath"
	"strings"
)

// LegacyDataExists reports whether dataDir contains any legacy JSON/JSONL
// storage file that the importer understands.
func LegacyDataExists(dataDir string) bool {
	if strings.TrimSpace(dataDir) == "" {
		return false
	}
	singleFiles := []string{
		filepath.Join("bertcheck", "stats.json"),
		filepath.Join("activity", "stats.json"),
		filepath.Join("streams", "stats.json"),
		"channel_settings.json",
		filepath.Join("notifications", "state.json"),
		filepath.Join("currency", "balances.json"),
		filepath.Join("mudwrestle", "mudwrestle.json"),
		"counters.json",
		"signups.json",
		"tmknowledge.json",
		"votes.json",
		filepath.Join("place", "users.json"),
		filepath.Join("place", "ip-salt"),
	}
	for _, rel := range singleFiles {
		if info, err := os.Stat(filepath.Join(dataDir, rel)); err == nil && !info.IsDir() {
			return true
		}
	}
	dirs := []struct {
		subdir string
		suffix string
	}{
		{filepath.Join("activity", "events"), ".jsonl"},
		{"logs", ".jsonl"},
		{"quotes", ".json"},
		{"ada", ".json"},
		{"7tv", ".json"},
		{"randommaps", ".json"},
		{"markov", ".bin"},
	}
	for _, spec := range dirs {
		if files, err := listLegacyFiles(dataDir, spec.subdir, spec.suffix); err == nil && len(files) > 0 {
			return true
		}
	}
	if files, err := listLegacyFiles(dataDir, "place", ".jsonl"); err == nil {
		for _, rel := range files {
			if strings.HasPrefix(filepath.Base(rel), "events-") {
				return true
			}
		}
	}
	return false
}

// LegacyImportCommand returns the command printed by the startup guard.
func LegacyImportCommand(dataDir, dbPath string) string {
	return "pizza-son migrate --data " + dataDir + " --db " + dbPath
}
