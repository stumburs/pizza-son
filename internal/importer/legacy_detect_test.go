package importer

import "testing"

func TestLegacyDataExists(t *testing.T) {
	empty := t.TempDir()
	if LegacyDataExists(empty) {
		t.Error("empty dir reported as legacy data")
	}
	withDb := t.TempDir()
	writeFixtureFile(t, withDb, "pizza-son.db", "not considered legacy")
	if LegacyDataExists(withDb) {
		t.Error("database file alone should not count as legacy data")
	}
	withQuotes := t.TempDir()
	writeFixtureFile(t, withQuotes, "quotes/chan.json", "[]")
	if !LegacyDataExists(withQuotes) {
		t.Error("quotes file not detected")
	}
	withLogs := t.TempDir()
	writeFixtureFile(t, withLogs, "logs/chan.jsonl", "")
	if !LegacyDataExists(withLogs) {
		t.Error("empty log file not detected")
	}
}
