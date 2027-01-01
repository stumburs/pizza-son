package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"pizza-son/internal/storage"
	"strings"
	"time"
)

const toolVersion = "1"

type Options struct {
	DataDir      string
	DBPath       string
	DryRun       bool
	SkipBadLines bool
}

type ChannelSummary struct {
	Platform        string
	Channel         string
	RecordsRead     int
	RecordsInserted int
	RecordsSkipped  int
	OldTotal        int
	NewTotal        int
	RawEvents       int
	Baseline        int
}

type FileSummary struct {
	Path            string
	Kind            string
	RecordsRead     int
	RecordsInserted int
	RecordsSkipped  int
	OldTotal        int
	NewTotal        int
	Channels        []ChannelSummary
	Status          string
	Message         string
	Warnings        []string
}

type Summary struct {
	DryRun   bool
	Files    []FileSummary
	Warnings []string
}

func (s Summary) Print(w io.Writer) {
	if s.DryRun {
		fmt.Fprintln(w, "Dry run: no database will be written.")
	}
	for _, f := range s.Files {
		fmt.Fprintf(w, "%s: status=%s records_read=%d records_inserted=%d records_skipped=%d old_total=%d new_total=%d\n",
			f.Path, f.Status, f.RecordsRead, f.RecordsInserted, f.RecordsSkipped, f.OldTotal, f.NewTotal)
		if f.Message != "" {
			fmt.Fprintf(w, "  %s\n", f.Message)
		}
		for _, ch := range f.Channels {
			fmt.Fprintf(w, "  channel %s (%s): records_read=%d records_inserted=%d records_skipped=%d old_total=%d new_total=%d raw_events=%d baseline=%d\n",
				ch.Channel, ch.Platform, ch.RecordsRead, ch.RecordsInserted, ch.RecordsSkipped, ch.OldTotal, ch.NewTotal, ch.RawEvents, ch.Baseline)
		}
		for _, warning := range f.Warnings {
			fmt.Fprintf(w, "  warning: %s\n", warning)
		}
	}
	for _, warning := range s.Warnings {
		fmt.Fprintf(w, "warning: %s\n", warning)
	}
}

// Run validates flags, builds a temporary database, imports legacy data,
// verifies it and only then renames the database into place.
func Run(ctx context.Context, opts Options) (Summary, error) {
	summary := Summary{DryRun: opts.DryRun}
	if strings.TrimSpace(opts.DataDir) == "" {
		return summary, errors.New("--data is required")
	}
	if strings.TrimSpace(opts.DBPath) == "" {
		return summary, errors.New("--db is required")
	}
	info, err := os.Stat(opts.DataDir)
	if err != nil {
		return summary, fmt.Errorf("data directory %s: %w", opts.DataDir, err)
	}
	if !info.IsDir() {
		return summary, fmt.Errorf("--data %s is not a directory", opts.DataDir)
	}
	if _, err := os.Stat(opts.DBPath); err == nil {
		return summary, fmt.Errorf("refusing to overwrite existing database %s", opts.DBPath)
	} else if !os.IsNotExist(err) {
		return summary, fmt.Errorf("stat database %s: %w", opts.DBPath, err)
	}

	targetDir := filepath.Dir(opts.DBPath)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return summary, fmt.Errorf("create database directory: %w", err)
	}
	tmpFile, err := os.CreateTemp(targetDir, "."+filepath.Base(opts.DBPath)+".tmp-*")
	if err != nil {
		return summary, fmt.Errorf("create temporary database: %w", err)
	}
	tempPath := tmpFile.Name()
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tempPath)
		return summary, err
	}
	_ = os.Remove(tempPath)
	cleanupTemp := func() {
		for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
			_ = os.Remove(tempPath + suffix)
		}
	}
	defer cleanupTemp()

	db, err := storage.Open(tempPath)
	if err != nil {
		return summary, fmt.Errorf("open temporary database: %w", err)
	}
	startedAt := time.Now().Unix()

	runFile := func(relPath, kind string, fn func() (FileSummary, error)) error {
		full := filepath.Join(opts.DataDir, relPath)
		if _, err := os.Stat(full); err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		fs, err := fn()
		if fs.Path == "" {
			fs.Path = relPath
		}
		if fs.Kind == "" {
			fs.Kind = kind
		}
		if err != nil {
			if fs.Status == "" {
				fs.Status = "error"
			}
			if fs.Message == "" {
				fs.Message = err.Error()
			}
			summary.Files = append(summary.Files, fs)
			return err
		}
		if fs.Status == "" {
			fs.Status = "ok"
		}
		summary.Files = append(summary.Files, fs)
		return nil
	}

	if err := runFile(filepath.Join("bertcheck", "stats.json"), "bert_stats_json", func() (FileSummary, error) {
		fs, err := importBertFile(ctx, db, opts.DataDir, opts)
		fs.Path = filepath.Join("bertcheck", "stats.json")
		return fs, err
	}); err != nil {
		_ = db.Close()
		return summary, err
	}

	for _, spec := range []struct {
		subdir   string
		kind     string
		importFn func(context.Context, *storage.DB, string, string, Options) (FileSummary, error)
	}{
		{"quotes", "quotes_json", importQuoteFile},
		{"7tv", "7tv_json", importEmoteFile},
		{"ada", "ada_json", importConversationFile},
	} {
		files, err := listLegacyFiles(opts.DataDir, spec.subdir, ".json")
		if err != nil {
			_ = db.Close()
			return summary, fmt.Errorf("list %s files: %w", spec.subdir, err)
		}
		for _, relPath := range files {
			relPath := relPath
			importFn := spec.importFn
			if err := runFile(relPath, spec.kind, func() (FileSummary, error) {
				return importFn(ctx, db, opts.DataDir, relPath, opts)
			}); err != nil {
				_ = db.Close()
				return summary, err
			}
		}
	}

	if err := runFile("channel_settings.json", "channel_settings_json", func() (FileSummary, error) {
		return importChannelSettingsFile(ctx, db, opts.DataDir, opts)
	}); err != nil {
		_ = db.Close()
		return summary, err
	}
	if err := runFile(filepath.Join("notifications", "state.json"), "notifications_json", func() (FileSummary, error) {
		return importNotificationsFile(ctx, db, opts.DataDir, opts)
	}); err != nil {
		_ = db.Close()
		return summary, err
	}

	if err := runFile(filepath.Join("streams", "stats.json"), "streams_json", func() (FileSummary, error) {
		return importStreamsFile(ctx, db, opts.DataDir, opts)
	}); err != nil {
		_ = db.Close()
		return summary, err
	}

	activityFiles, err := importActivity(ctx, db, opts.DataDir, opts)
	if err != nil {
		summary.Files = append(summary.Files, activityFiles...)
		_ = db.Close()
		return summary, err
	}
	summary.Files = append(summary.Files, activityFiles...)

	logFiles, err := listLegacyFiles(opts.DataDir, "logs", ".jsonl")
	if err != nil {
		_ = db.Close()
		return summary, fmt.Errorf("list log files: %w", err)
	}
	for _, relPath := range logFiles {
		relPath := relPath
		if err := runFile(relPath, "chat_logs_jsonl", func() (FileSummary, error) {
			return importLogFile(ctx, db, opts.DataDir, relPath, opts)
		}); err != nil {
			_ = db.Close()
			return summary, err
		}
	}
	if len(logFiles) > 0 {
		if err := verifyAllChatLogs(ctx, db, opts.DataDir); err != nil {
			_ = db.Close()
			return summary, err
		}
	}

	for _, spec := range []struct {
		relPath  string
		kind     string
		importFn func(context.Context, *storage.DB, string, Options) (FileSummary, error)
	}{
		{filepath.Join("currency", "balances.json"), "currency_json", importCurrencyFile},
		{filepath.Join("mudwrestle", "mudwrestle.json"), "mudwrestle_json", importMudwrestleFile},
		{"counters.json", "counters_json", importCountersFile},
		{"signups.json", "signups_json", importSignupsFile},
		{"tmknowledge.json", "tmknowledge_json", importTMKnowledgeFile},
		{"votes.json", "votes_json", importVotesFile},
	} {
		spec := spec
		if err := runFile(spec.relPath, spec.kind, func() (FileSummary, error) {
			return spec.importFn(ctx, db, opts.DataDir, opts)
		}); err != nil {
			_ = db.Close()
			return summary, err
		}
	}

	randomMapFiles, err := listLegacyFiles(opts.DataDir, "randommaps", ".json")
	if err != nil {
		_ = db.Close()
		return summary, fmt.Errorf("list random map files: %w", err)
	}
	for _, relPath := range randomMapFiles {
		relPath := relPath
		if err := runFile(relPath, "randommaps_json", func() (FileSummary, error) {
			return importRandomMapFile(ctx, db, opts.DataDir, relPath, opts)
		}); err != nil {
			_ = db.Close()
			return summary, err
		}
	}

	markovFiles, err := listLegacyFiles(opts.DataDir, "markov", ".bin")
	if err != nil {
		_ = db.Close()
		return summary, fmt.Errorf("list markov files: %w", err)
	}
	for _, relPath := range markovFiles {
		relPath := relPath
		if err := runFile(relPath, "markov_bin", func() (FileSummary, error) {
			return importMarkovFile(ctx, db, opts.DataDir, relPath)
		}); err != nil {
			_ = db.Close()
			return summary, err
		}
	}

	placeFiles, err := importPlace(ctx, db, opts.DataDir, opts)
	if err != nil {
		summary.Files = append(summary.Files, placeFiles...)
		_ = db.Close()
		return summary, err
	}
	summary.Files = append(summary.Files, placeFiles...)

	completedAt := time.Now().Unix()
	runFiles := make([]storage.ImportFileRecord, 0, len(summary.Files))
	for _, f := range summary.Files {
		runFiles = append(runFiles, storage.ImportFileRecord{
			Path:            f.Path,
			Kind:            f.Kind,
			RecordsRead:     f.RecordsRead,
			RecordsInserted: f.RecordsInserted,
			RecordsSkipped:  f.RecordsSkipped,
			Status:          f.Status,
			Message:         f.Message,
		})
	}
	summaryJSON, err := json.Marshal(summary)
	if err != nil {
		_ = db.Close()
		return summary, err
	}
	if _, err := db.RecordCompletedImportRun(ctx, opts.DataDir, startedAt, completedAt, toolVersion, string(summaryJSON), runFiles); err != nil {
		_ = db.Close()
		return summary, fmt.Errorf("record import run: %w", err)
	}
	if err := db.Checkpoint(ctx); err != nil {
		_ = db.Close()
		return summary, fmt.Errorf("checkpoint database: %w", err)
	}
	if err := db.Close(); err != nil {
		return summary, fmt.Errorf("close temporary database: %w", err)
	}

	if opts.DryRun {
		return summary, nil
	}
	if err := os.Rename(tempPath, opts.DBPath); err != nil {
		return summary, fmt.Errorf("rename temporary database into place: %w", err)
	}
	return summary, nil
}
