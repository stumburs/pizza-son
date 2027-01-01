# Storage inventory and proposed SQLite schema

Status: proposal for approval. No storage code has been changed yet.

## 1. Inventory of files read or written

### 1.1 Mutable runtime data to migrate

| Path / pattern | Go type / encoding | Writers | Readers | Notes |
|---|---|---|---|---|
| `data/bertcheck/stats.json` | `map[string]*services.ChannelData` (JSON) | `BertService` via `store.Store.Save` in `RegisterActivation`, `AddBert`, `RemoveBert`, admin purge/remove (`bertadmin.go`), and legacy `bert_counts` migration in `load` | `BertService.load`; web `/api/global`, `/api/channel`, `/api/user`, `/api/site/summary`, panel bert endpoints (`panel_bert.go`) | Channel key, channel data contains `berts`, `user_stats`, channel + per-user daily/hourly maps, `goldenzazabert_events`, `activation_log`; user stats may contain legacy `bert_counts`; defaults missing fields to zero/nil; `daily`/`hourly` keys are local-time strings (`2006-01-02` and `2006-01-02 15:00`). |
| `data/bertcheck/stats.json.bak-*` | Raw copy of stats JSON | `BertService.backupForAdminChange` before purge/remove | Manual rollback only | Existing admin behavior writes a timestamped backup next to the stats file. New behavior should preserve backup-before-destructive-admin-action (e.g. `VACUUM INTO`/SQLite backup next to DB); these backup files are not read by the app. |
| `data/activity/stats.json` | `services.ActivityData` (JSON) | `ActivityService.saveLocked` (flush loop, close, schema migration) | `ActivityService.load`; web `/api/activity/*`, `/api/site/summary` | `version` currently 1. Loading version <1 resets listener metrics/usage/user listener counts. Legacy entries may be missing fields. |
| `data/activity/events/events-YYYY-MM-DD.jsonl` | One `services.ActivityEvent` per line | `ActivityService.writeEventLocked` (append; file rotated by local day of event timestamp) | No runtime reader; analytics/raw event source, tests | Event contains explicit `platform`, `channel`, `kind`, `timestamp`, `user_id`, `username`, `target`, `is_command`. File day uses local time. Source of truth for activity totals; old stats may predate event logging. |
| `data/streams/stats.json` | `services.StreamStatsData` (JSON) | `StreamStatsService.Track` via `store.Save` | `newStreamStatsService`; web `/api/site/summary` via `Snapshot()` | `channels` completed seconds per channel, `active` current sessions (`started_at`, `last_seen`), `streams` completed history records (`channel`, `started_at`, `ended_at`, `seconds`). Legacy files may have no `streams` key. Completed history can be less than `channels[].seconds` (baseline storage needed). |
| `data/logs/<channel>.jsonl` | One `services.LogEntry` per line | `LoggerService.Log` (append; one file per channel) | No runtime reader in this repo (external/offline consumers) | `Timestamp` is Unix milliseconds: confirmed in code (`time.Now().UnixMilli()`) and sample data (`1772552100222`, about 2026-03). No `platform` field; channel appears in both filename and entry. |
| `data/quotes/<channel>.json` | `[]services.Quote` (JSON) | `QuoteService.Add`/`save` (rewrites full array) | `QuoteService.getOrLoad`; web `/api/quotes` (`internal/web/quotes.go`) | Array order defines quote numbers. `created_at` is a date string (`YYYY-MM-DD`), not an instant. Numeric channel filenames exist in legacy data (e.g. Discord snowflakes) and are skipped by public `/api/quotes`. |
| `data/channel_settings.json` | `map[string]*services.ChannelSettings` (JSON) | `ChannelSettingsService.save` from enable/disable/bulk methods | `ChannelSettingsService.load`; panel commands/listeners/save | Maps of disabled commands/listeners (`map[string]bool`) plus optional `toggle_off_snapshot` containing maps. Channel keys are lower-case in practice. |
| `data/notifications/state.json` | `services.notificationState` (`records` map keyed by `lower(channel)\|webhook`) | `NotificationService.saveLocked` on start/update/finish/prune | `NewNotificationService` | Record includes `channel`, `webhook`, `message_id`, `message`, `started_at`, `last_live_at`, and embedded `StreamInfo` (field names have no JSON tags: `GameName`, `StreamTitle`, `ChannelName`, `ViewerCount`, `ChannelTags`, `ThumbnailURL`, `StartedAt`). Webhooks are secrets: never print them in importer logs. |
| `data/ada/<channel>.json` | `[]services.ConversationPair` (JSON) | `AdaService.saveDatabase` after learning | `AdaService.getOrLoadDatabase` | If the file does not exist, service uses `defaultDatabase` in memory (does not write until learning). An existing empty file loads as an empty list, not defaults — migration must preserve the difference between “no file” and “empty file”. |
| `data/currency/balances.json` | `map[string]int` (JSON) | `CurrencyService.save` on Add/Deduct/Set/Give | `CurrencyService.load` | Key is user ID. `!slices` and the currency listener are Twitch-only; legacy keys are Twitch numeric user IDs (~8–10 digits). No channel scope: balance is global across Twitch channels. |
| `data/mudwrestle/mudwrestle.json` | `map[string]*services.MudwrestleStats` (JSON) | `MudwrestleService.save` on RecordWin/RecordLoss | `MudwrestleService.load` | Key is Twitch user ID; stats global across channels. Fields `wins`, `losses`, `slices_won`, `slices_lost`. |
| `data/counters.json` | `[]*services.Counter` (JSON) | `CounterService.save` on Add/Remove/Increment/Set | `CounterService.load` | Flat list keyed logically by `(channel, name)`; fields `name`, `value`, `channel`, `message`. |
| `data/signups.json` | `[]commands.SignupEntry` (JSON) | `commands.saveSignups` | `commands.loadSignups` | Twitch-only command; contains `user_id`, `username`, `display_name`, `twitch_url`, `signed_up_at` (RFC3339), `signed_up_from` channel, `signed_up_from_viewers`, `first_message`. |
| `data/tmknowledge.json` | `services.TMKnowledgeData` (`entries` array, JSON) | `TMKnowledgeService.Add`/`Remove` via `store.Save` | `TMKnowledgeService` load/commands/placeholders | Global list, order/numbering matters (`#1..N`; removal shifts numbers). Fields `content`, `added_by`, `added_at` (`YYYY-MM-DD` date). |
| `data/votes.json` | `[]web.VoteBallot` (JSON) | `web.VoteStore.AddBallot`/`save` | `web.NewVoteStore`, `/api/vote/results` | Public site global ballots; `voter`, ordered `ranking []string`, `timestamp` (UTC `time.Time`). No channel/platform in legacy data. |
| `data/place/events-YYYY-MM.jsonl` | One `place.Event` per line | `place.Store.appendEventLocked` (monthly append by UTC month) | `place.Store.replayEvents` | Source of truth for canvas/timelapse; fields `rev`, `user`, `name`, `ip` (IP hash), `x`, `y`, `color`, `ts`. Revision 0 events get assigned in replay; invalid JSON lines skipped on replay. |
| `data/place/users.json` | `map[string]string` (JSON) | `place.Store.saveUsersLocked` on `SetName` | `place.Store.loadUsers` | Public display names keyed by anonymous user ID. |
| `data/place/ip-salt` | Raw random bytes (not JSON) | `place.Store.loadSalt` (atomic write if missing/new) | `loadSalt`, `HashIP` | Secret salt for IP hashing; preserve exactly, never print. Treated as data/secret, migrate into DB metadata. |
| `data/markov/<channel>.bin` | Opaque gob-encoded `mgo.Ngram` (`map[string][]string`) | `MarkovService.Learn` -> `mgo.WriteNgrams` on autosave interval | `MarkovService.getOrCreate` -> `mgo.ReadNgrams` | Learned state (not JSON, but mutable runtime data). Proposed: migrate bytes as a BLOB in SQLite and decode/re-encode without temp files. Existing binary files are not JSON but are part of “everything”; confirm below. |
| `data/7tv/<channel>.json` | `[]services.SevenTVEmote` (JSON) | `SevenTVService.Fetch` -> `saveToFile` | `SevenTVService.loadAll`; web `/api/quotes` (`loadQuoteEmotes`); bert broadcast emote IDs | Refetchable cache, but existing files may be needed offline and public quote rendering uses them. Proposed: migrate into `emotes` table (also eliminates old file write path). |

### 1.2 Config, prompts, model assets and derived/orphaned files

| Path / pattern | What it is | Readers / writers | Classification |
|---|---|---|---|
| `config.toml` | Bot config + Twitch tokens, Discord/Fluxer tokens, webhooks | `config.Load`/`Reload`/`Get`; `config.Save` called by `TwitchService` token refresh | Config (leave as file). Contains secrets; do not migrate or print. Reload command rereads file. |
| `prompts/*.txt`, `prompts/prompts.json` | Prompt text and command metadata | `commands/ollama_prompts.go` at init; `services/ollama_service.go` reads per-command prompts | Prompts/config (leave as files). |
| `data/rnn/weights.json`, `data/rnn/vocab.json` (plus `_old`/`_v2` files seen in copies) | RNN model weights/vocab | `NewRNNService` read-only | Model assets (leave as files; huge, not mutable state). |
| `data/place/state.gob.gz` | `place.diskSnapshot` gob+gzip (`Version 3`) | `SaveSnapshot` (also snapshot loop/every 5000 events/Close); `loadSnapshot` | Derived cache: event log is source of truth. Do not migrate; rebuild from `place_events` (or keep as SQLite-derived snapshot only if needed). Proposed: stop writing this file after cutover. |
| `data/place/ip-salt` | see above | see above | Migrate (secret bytes in DB meta). |
| `data/7tv/<channel>.txt` | Plain list of emote names (e.g. one per line) | No reader/writer in current repo; not referenced by code | Orphaned/exported cache artifact. Proposal: leave untouched, report as ignored, do not import. |
| `data/bertcheck/old_stats.json`, `stats_borked.json`, `test_stats.json` | Additional legacy/test JSON files seen in backup data dirs | Not referenced by current code (`bertcheck.go` only uses `stats.json`) | Unreferenced backups/test data. Proposal: do not import canonical schema from them; report as ignored, leave untouched. |
| `internal/web/data/channel_settings.json` | Small tracked example/stale file containing older `user_overrides`/`until` fields not present in current `services.ChannelSettings` | Not read by current code | Static sample/legacy artifact; leave as file. |
| `docs/quotes/<channel>.md`, `docs/commands.md`, etc. | Public docs-site snapshots | Legacy external `tools/genquotes`/`tools/gendocs` (not in current working tree; found in adjacent backups) read `data/quotes/*.json` + `data/7tv/*.json` and write markdown | Derived public-site snapshots, not bot data. Do not import into DB. If docs generation is still used, update generator to read SQLite; otherwise leave untouched. Current web `/api/quotes` and `/api/docs` build responses live from services/registry. |
| `web/build/**`, `web/.svelte-kit/**`, `build/pizza-son` | Built site/app assets/binaries | Web frontend/API consumers | Not runtime state; leave as files. |
| `/tmp` WAV/TXT and `*.txt` in STT service | Temporary speech-to-text files | `stt_service.go`, removed after use | Ephemeral; not persistent storage. |
| test temp files (`t.TempDir()`, test fixtures) | Test-only JSON/JSONL | Tests | Not runtime storage; useful as importer/schema test patterns. |

### 1.3 Web server, public site and admin tools that touch storage

- `internal/web/server.go` exposes `/api/global`, `/api/channel`, `/api/user` (bert stats in memory), `/api/site/summary` (activity + bert + stream snapshot), `/api/emotes` (7TV), `/api/quotes` (reads `data/quotes` + `data/7tv` from disk on every request), `/api/activity/*`, `/api/vote/*` (`data/votes.json`), `/api/panel/*` (channel settings + bert purge/delete).
- Bert admin endpoints (`panel_bert.go`) use `BertService` in memory and persist via `stats.json`; destructive actions call `backupForAdminChange` first. `PurgeUserActivations`, `PurgeUserActivationsApprox`, `RemoveUser` update aggregates, activation log, gold events, and recalc `LastSeen`; exact purge removes logged rows, approximate purge decrements hourly/daily/records/totals and randomly drops gold events. New schema must keep these semantics including baseline data.
- Public site frontend (`web/src`, built in `web/build`) consumes the HTTP API, not files directly. Older docs snapshots in `docs/quotes/*.md` are generated outside the live API as noted above.
- No other admin editor/dashboard processes found in the repo. `data/place` is served by the public place endpoints in `internal/web/place.go` using `place.Store`.
- `API.md` documents that state lives on the bot machine and the bot must be running; after cutover the same API endpoints should be backed by SQLite.

### 1.4 Legacy formats observed in backup copies (migration fixtures)

- `bertcheck/stats.json`: some channels have `bert_records` but empty daily/hourly and no `activation_log`; totals can far exceed hourly/daily maps; channel hourly totals can differ slightly from sum of user hourly totals; `old_stats.json` uses legacy `bert_counts` with no `bert_records`. Example backup had 7 channels, 2 numeric (Discord snowflake) channels, 100+ users, 0 activation log rows.
- `logs/*.jsonl`: timestamps are Unix ms (`1772552100222`); channel and filename match; both twitch names and numeric snowflake channel files present.
- `quotes/*.json`: array order is numbering; includes numeric channel file; `created_at` dates are plain strings.
- `ada/*.json`: arrays of `{input, response}` per channel, including a numeric channel file.
- `channel_settings.json`: disabled maps contain `true` values; some channels have empty maps.
- `7tv/*.json`: arrays of `{name, id}`; `7tv/*.txt` plain names.
- `tmknowledge.json`/`signups.json`/`counters.json`: shapes match Go structs above. (A sibling backup also contains unrelated newer files not referenced by this repo, e.g. marketplace data; not part of this migration.)

## 2. Proposed SQLite schema

Conventions:

- Driver `modernc.org/sqlite`; one DB file (default path configurable, e.g. `data/pizza-son.db`); `PRAGMA journal_mode=WAL`, `busy_timeout=5000`, `foreign_keys=1`; start `SetMaxOpenConns(1)`.
- Goose SQL migrations embedded; applied at startup.
- Every record table carries `platform TEXT NOT NULL` and `channel TEXT NOT NULL DEFAULT ''` (global records use `platform='global'` / `channel=''`, or `platform='twitch'` with empty channel where legacy data is Twitch-global). Service-specific channel casing behavior is preserved (activity aggregation uses lower-case, etc.).
- Timestamps are UTC Unix integers with unit in the column name: `*_s` seconds, `*_ms` milliseconds (chat logs), `*_ns` nanoseconds (where legacy `time.Time` had sub-second precision). Date-only legacy strings (`quotes.created_at`, `tmknowledge.added_at`) stay as `TEXT` date labels to preserve display values; `signups.signed_up_at` RFC3339 is stored as `signed_up_at_s`. All timestamp columns documented below include their unit.
- Raw events are the source of truth for bert activations, activity events, place events, chat logs, stream history, goldenzazabert events, etc. Aggregates are computed with queries.
- Writes touching more than one row use transactions.
- `import_runs` records completed imports; bot startup checks it. Legacy files are never modified/moved/deleted.

### 2.1 Control / metadata

```text
schema migrations: goose_db_version (managed by goose)
import_runs
  id INTEGER PK
  data_dir TEXT NOT NULL
  started_at_s INTEGER NOT NULL
  completed_at_s INTEGER              -- NULL while running; set on success
  tool_version TEXT
  summary_json TEXT                   -- optional per-file/channel read/inserted/skipped summary

import_run_files
  id INTEGER PK
  run_id INTEGER NOT NULL REFERENCES import_runs(id)
  path TEXT NOT NULL
  kind TEXT NOT NULL                  -- legacy file type
  records_read INTEGER NOT NULL
  records_inserted INTEGER NOT NULL
  records_skipped INTEGER NOT NULL
  status TEXT NOT NULL                -- ok / skipped / error
  message TEXT

meta
  key TEXT PRIMARY KEY
  value BLOB NOT NULL
  -- stores place ip-salt (key='place_ip_salt') and other small non-secret metadata
```

Bot startup rule: if legacy data exists under `--data`/default `data` and there is no `import_runs` row with `completed_at_s IS NOT NULL`, refuse to start and print `pizza-son migrate --data <dir> --db <file>`.

### 2.2 Bert statistics

```text
bert_channels
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  PRIMARY KEY (platform, channel)

bert_catalog                       -- ChannelData.Berts, preserving list order
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  position INTEGER NOT NULL          -- 0-based array position
  name TEXT NOT NULL
  PRIMARY KEY (platform, channel, name)
  UNIQUE (platform, channel, position)

bert_activations                   -- ActivationLog: raw per-activation events
  id INTEGER PRIMARY KEY
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  username TEXT NOT NULL
  bert TEXT NOT NULL
  timestamp_ns INTEGER NOT NULL
  is_zaza INTEGER NOT NULL DEFAULT 0
  is_zaza_l INTEGER NOT NULL DEFAULT 0
  double_zaza INTEGER NOT NULL DEFAULT 0
  INDEX (platform, channel, timestamp_ns)
  INDEX (platform, channel, username, bert)

goldenzazabert_events              -- hall-of-fame entries (legacy list + new events)
  id INTEGER PRIMARY KEY
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  username TEXT NOT NULL
  timestamp_ns INTEGER NOT NULL
  INDEX (platform, channel, username, timestamp_ns)

-- Baseline tables absorb surplus in legacy aggregates not backed by raw events.
-- Built by comparing old stats.json with raw activation sums; never invent rows in bert_activations.
bert_baseline_user_berts
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  username TEXT NOT NULL
  bert TEXT NOT NULL
  count INTEGER NOT NULL             -- surplus count (not negative; negative -> report/abort)
  zaza_count INTEGER NOT NULL DEFAULT 0
  zaza_l_count INTEGER NOT NULL DEFAULT 0
  double_zaza_count INTEGER NOT NULL DEFAULT 0
  first_seen_ns INTEGER               -- legacy extreme (nullable/0 if zero)
  last_seen_ns INTEGER
  PRIMARY KEY (platform, channel, username, bert)

bert_baseline_channel_hours
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  hour_start_s INTEGER NOT NULL      -- UTC instant of local hour key start
  count INTEGER NOT NULL
  PRIMARY KEY (platform, channel, hour_start_s)

bert_baseline_user_hours
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  username TEXT NOT NULL
  hour_start_s INTEGER NOT NULL
  count INTEGER NOT NULL
  PRIMARY KEY (platform, channel, username, hour_start_s)

-- Optional day-only residual only when legacy daily cannot be derived from hourly
-- (reported as irreconcilable if inconsistent with hourly; prefer hour baselines).
bert_baseline_channel_days
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  local_day TEXT NOT NULL            -- YYYY-MM-DD local key
  count INTEGER NOT NULL
  PRIMARY KEY (platform, channel, local_day)

bert_baseline_user_days
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  username TEXT NOT NULL
  local_day TEXT NOT NULL
  count INTEGER NOT NULL
  PRIMARY KEY (platform, channel, username, local_day)
```

Queries combine raw `bert_activations` + baseline rows: totals/flags per user/bert = raw sums + baseline; first/last seen = min/max of raw and baseline extremes; daily/hourly = raw timestamp grouped in bot local TZ + baseline hours/days. Legacy `bert_counts` is converted exactly like current `load` (into record counts with first/last set to import/load time, or baseline record with zero/import time if no timestamps). Negative differences or sums that cannot be reconciled with stored totals are reported and fail verification (see §4).

Rollback behavior to preserve:

- Exact purge deletes raw `bert_activations` rows in range and adjusts/removes corresponding baseline rows if the legacy aggregate was represented as baseline (a purge can only remove from baseline using the existing approximate-purge rules; exact purge only touches logged events, matching current behavior).
- Approximate purge uses user hourly timeline (raw events + user-hour baselines), bert record weights (raw user-bert totals + user-bert baselines), channel/user daily/hourly updates, removes/drops goldenzazabert events, clamps record zaza counts and recomputes `LastSeen` from remaining raw activations, falling back to baseline/FirstSeen. Do all updates in a transaction.
- Remove user removes raw activations, baselines, gold events, and user state; decrements channel timeline using user daily/hourly totals supplied by raw+baseline queries.
- Admin backup before destructive action: use SQLite backup/`VACUUM INTO` to a timestamped `*.bak-*` file next to the database instead of copying stats.json.

### 2.3 Activity statistics

```text
activity_events                    -- raw ActivityEvent stream (from JSONL + new writes)
  id INTEGER PRIMARY KEY
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  kind TEXT NOT NULL CHECK (kind IN ('message','command','listener'))
  timestamp_ns INTEGER NOT NULL
  user_id TEXT NOT NULL DEFAULT ''
  username TEXT NOT NULL DEFAULT ''
  target TEXT NOT NULL DEFAULT ''
  is_command INTEGER NOT NULL DEFAULT 0
  INDEX (platform, channel, timestamp_ns)
  INDEX (platform, channel, kind, timestamp_ns)
  INDEX (platform, username)

activity_baseline_channel_hours
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  kind TEXT NOT NULL CHECK (kind IN ('message','command','listener'))
  hour_start_s INTEGER NOT NULL
  count INTEGER NOT NULL
  PRIMARY KEY (platform, channel, kind, hour_start_s)

activity_baseline_channel_days     -- day-only residual if legacy daily not derivable from hourly
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  kind TEXT NOT NULL
  local_day TEXT NOT NULL
  count INTEGER NOT NULL
  PRIMARY KEY (platform, channel, kind, local_day)

activity_baseline_users            -- per-user surplus totals + legacy extremes
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  username TEXT NOT NULL             -- lower-case, matching service keys
  messages INTEGER NOT NULL DEFAULT 0
  commands INTEGER NOT NULL DEFAULT 0
  listener_activations INTEGER NOT NULL DEFAULT 0
  first_seen_ns INTEGER
  last_seen_ns INTEGER
  PRIMARY KEY (platform, channel, username)

activity_baseline_usage            -- surplus command/listener usage totals
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  kind TEXT NOT NULL CHECK (kind IN ('command','listener'))
  target TEXT NOT NULL               -- lower-case command/listener name
  count INTEGER NOT NULL
  PRIMARY KEY (platform, channel, kind, target)
```

Load compatibility: apply legacy `version < 1` listener reset during import (drop legacy listener metrics/usage/user listener counts) so new code matches old service behavior for old files. Import baseline stats after applying the same reset. Queries build global/channel/user metrics from raw events + baseline; usernames/channels lower-cased as current service does. Activity `channel` in raw event remains as stored for fidelity; aggregates group case-insensitively/lower-case consistent with current code.

### 2.4 Stream statistics

```text
streams                            -- completed stream history
  id INTEGER PRIMARY KEY
  platform TEXT NOT NULL             -- 'twitch' for legacy/config channels
  channel TEXT NOT NULL
  started_at_ns INTEGER NOT NULL
  ended_at_ns INTEGER NOT NULL
  seconds INTEGER NOT NULL
  INDEX (platform, channel, started_at_ns)

stream_active                      -- current active sessions (one per channel)
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  started_at_ns INTEGER NOT NULL
  last_seen_ns INTEGER NOT NULL
  PRIMARY KEY (platform, channel)

stream_baselines                   -- surplus stored channel totals not covered by streams history
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  seconds INTEGER NOT NULL
  PRIMARY KEY (platform, channel)
```

Snapshot totals per channel = sum(streams.seconds) + stream_baselines.seconds + active elapsed (`last_seen - started_at`, if positive); total = sum channels. Legacy `channels` seconds minus sum(history seconds for channel) creates baseline; negative difference reported/fails verification. Active sessions are not part of completed baseline unless legacy `channels` included them (compare against history only, per current `finishLocked` behavior).

### 2.5 Quotes, emotes, votes, settings, notifications, conversations

```text
quotes
  id INTEGER PRIMARY KEY
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  position INTEGER NOT NULL          -- 1-based array position / quote number
  text TEXT NOT NULL
  added_by TEXT NOT NULL DEFAULT ''
  created_at TEXT NOT NULL DEFAULT ''  -- legacy YYYY-MM-DD date label
  UNIQUE (platform, channel, position)
  INDEX (platform, channel, position)

emotes                             -- 7TV cache (migrated from data/7tv/*.json)
  id INTEGER PRIMARY KEY
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  position INTEGER NOT NULL
  name TEXT NOT NULL
  emote_id TEXT NOT NULL
  UNIQUE (platform, channel, position)
  INDEX (platform, channel, name)

vote_ballots
  id INTEGER PRIMARY KEY
  platform TEXT NOT NULL DEFAULT 'global'
  channel TEXT NOT NULL DEFAULT ''
  voter TEXT NOT NULL
  timestamp_ns INTEGER NOT NULL

vote_ballot_entries
  ballot_id INTEGER NOT NULL REFERENCES vote_ballots(id) ON DELETE CASCADE
  position INTEGER NOT NULL           -- 0-based rank, best -> worst
  name TEXT NOT NULL
  PRIMARY KEY (ballot_id, position)

channel_settings
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  has_toggle_snapshot INTEGER NOT NULL DEFAULT 0
  PRIMARY KEY (platform, channel)

channel_setting_switches            -- currently disabled commands/listeners
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  kind TEXT NOT NULL CHECK (kind IN ('command','listener'))
  name TEXT NOT NULL                  -- stored as already-lowercased by service
  PRIMARY KEY (platform, channel, kind, name)

channel_setting_snapshot_switches   -- entries captured by DisableAll snapshot
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  kind TEXT NOT NULL CHECK (kind IN ('command','listener'))
  name TEXT NOT NULL
  PRIMARY KEY (platform, channel, kind, name)

notifications
  id INTEGER PRIMARY KEY
  platform TEXT NOT NULL DEFAULT 'twitch'
  channel TEXT NOT NULL
  webhook TEXT NOT NULL               -- secret, do not log
  message_id TEXT NOT NULL DEFAULT ''
  message TEXT NOT NULL DEFAULT ''
  started_at_ns INTEGER
  last_live_at_ns INTEGER
  info_game_name TEXT NOT NULL DEFAULT ''
  info_stream_title TEXT NOT NULL DEFAULT ''
  info_channel_name TEXT NOT NULL DEFAULT ''
  info_viewer_count INTEGER NOT NULL DEFAULT 0
  info_channel_tags_json TEXT NOT NULL DEFAULT '[]'
  info_thumbnail_url TEXT NOT NULL DEFAULT ''
  info_started_at_ns INTEGER
  UNIQUE (platform, channel, webhook)

conversation_channels               -- marks channel had an ada file (even if empty)
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  PRIMARY KEY (platform, channel)

conversation_pairs
  id INTEGER PRIMARY KEY
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  position INTEGER NOT NULL
  input TEXT NOT NULL
  response TEXT NOT NULL
  UNIQUE (platform, channel, position)
```

Conversation behavior: channel absent from `conversation_channels` -> use `defaultDatabase` in memory (same as missing file); channel present with zero pairs -> empty list (same as existing empty file). Learning inserts header if absent and appends/saves pairs in a transaction.

### 2.6 Chat logs

```text
chat_logs
  id INTEGER PRIMARY KEY
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  username TEXT NOT NULL
  message TEXT NOT NULL
  timestamp_ms INTEGER NOT NULL       -- legacy UnixMilli
  first_msg INTEGER NOT NULL DEFAULT 0
  subscriber INTEGER NOT NULL DEFAULT 0
  vip INTEGER NOT NULL DEFAULT 0
  mod INTEGER NOT NULL DEFAULT 0
  broadcaster INTEGER NOT NULL DEFAULT 0
  INDEX (platform, channel, timestamp_ms)
  INDEX (timestamp_ms)
```

Import streams each `data/logs/<channel>.jsonl` line by line (large scanner buffer), derives channel from entry/filename, platform from channel classification; missing/invalid lines reported with file:line and fail unless `--skip-bad-lines`. Writes append rows in a transaction/batch.

### 2.7 Twitch-only global user data, counters, signups, TM knowledge

```text
currency_balances
  platform TEXT NOT NULL              -- 'twitch'
  user_id TEXT NOT NULL
  balance INTEGER NOT NULL
  PRIMARY KEY (platform, user_id)

mudwrestle_stats
  platform TEXT NOT NULL              -- 'twitch'
  user_id TEXT NOT NULL
  wins INTEGER NOT NULL DEFAULT 0
  losses INTEGER NOT NULL DEFAULT 0
  slices_won INTEGER NOT NULL DEFAULT 0
  slices_lost INTEGER NOT NULL DEFAULT 0
  PRIMARY KEY (platform, user_id)

counters
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  name TEXT NOT NULL
  value INTEGER NOT NULL DEFAULT 0
  message TEXT NOT NULL
  PRIMARY KEY (platform, channel, name)

signups
  id INTEGER PRIMARY KEY
  platform TEXT NOT NULL DEFAULT 'twitch'
  channel TEXT NOT NULL                -- signed_up_from
  user_id TEXT NOT NULL
  username TEXT NOT NULL
  display_name TEXT NOT NULL
  twitch_url TEXT NOT NULL
  signed_up_at_s INTEGER NOT NULL      -- parsed from RFC3339
  signed_up_from_viewers INTEGER NOT NULL DEFAULT 0
  first_message INTEGER NOT NULL DEFAULT 0
  INDEX (platform, user_id)

tm_knowledge
  id INTEGER PRIMARY KEY
  platform TEXT NOT NULL DEFAULT 'global'
  channel TEXT NOT NULL DEFAULT ''
  position INTEGER NOT NULL            -- list order/numbering
  content TEXT NOT NULL
  added_by TEXT NOT NULL DEFAULT ''
  added_at_date TEXT NOT NULL DEFAULT ''   -- legacy YYYY-MM-DD date label
  UNIQUE (platform, channel, position)
```

`currency_balances`/`mudwrestle_stats` remain global by user ID to preserve current behavior (no channel dimension existed). Counters/signups channel derived from field/filename; platform twitch for signups and Twitch-only command data.

### 2.8 Place canvas, Markov, misc

```text
place_events
  revision INTEGER PRIMARY KEY        -- Event.Rev; legacy 0 values must be handled deterministically
  platform TEXT NOT NULL DEFAULT 'global'
  channel TEXT NOT NULL DEFAULT ''
  user_id TEXT NOT NULL
  name TEXT NOT NULL DEFAULT ''
  ip_hash TEXT NOT NULL DEFAULT ''
  x INTEGER NOT NULL
  y INTEGER NOT NULL
  color INTEGER NOT NULL
  timestamp_ns INTEGER NOT NULL
  INDEX (timestamp_ns)
  INDEX (user_id)

place_users                          -- legacy users.json names
  platform TEXT NOT NULL DEFAULT 'global'
  channel TEXT NOT NULL DEFAULT ''
  user_id TEXT NOT NULL
  name TEXT NOT NULL
  PRIMARY KEY (platform, channel, user_id)

markov_ngrams                        -- legacy data/markov/<channel>.bin bytes (gob)
  platform TEXT NOT NULL
  channel TEXT NOT NULL
  ngrams BLOB NOT NULL
  updated_at_s INTEGER NOT NULL
  PRIMARY KEY (platform, channel)
```

`place/state.gob.gz` is not migrated (derived cache); place service replays `place_events` to rebuild canvas/users/stats. Place records are global/public web (`platform='global'`, empty channel); place salt is stored in `meta`. `berts`/`marks`/`chat` etc. all use the single DB; old write paths for JSON/JSONL (and markov bin if approved) get removed in step 6 while keeping legacy readers for the importer.

## 3. Legacy aggregate reconciliation / baselines

- **Bert**: raw activations from `activation_log` are authoritative. For each channel:
  - Compare legacy `hourly_activations` (parsed in `time.Local` using existing key formats) and `daily_activations` with raw event grouping in local timezone. Positive channel-level surplus goes to `bert_baseline_channel_hours` (and day residual only if needed). Positive per-user hourly/daily surplus goes to `bert_baseline_user_hours`/days. Positive per-record count/zaza surplus goes to `bert_baseline_user_berts`, carrying legacy `first_seen`/`last_seen` where present. `bert_counts` converts the same way current `load` converts it (all count, timestamp at load/import time).
  - User totals/records/timeline queries sum raw + baseline. Negative difference (raw > stored aggregate) or totals not reconcilable with recorded/baseline components is reported explicitly; importer fails verification instead of clamping. Existing tests/fixtures with `bert_counts`, missing fields, and consistent empty files must round-trip.
- **Activity**: raw events + baseline tables for channel hourly/day, user totals/first/last, usage totals. Legacy file version <1 resets listener data first as current loader does. Missing event files with stats-only history produce baseline rows. Negative/irreconcilable differences reported and fail verification.
- **Streams**: raw completed streams + `stream_baselines.seconds` per channel; compare legacy `channels[channel].seconds` vs sum completed history. Active sessions are migrated separately; totals match `Snapshot()` semantics. Negative difference reported/fails.
- **Timezone/DST**: legacy day/hour keys are local-time strings; importer parses them with `time.ParseInLocation` in the bot's current `time.Local` and stores UTC instants/baseline keys. Tests must cover DST spring-forward (missing hour) and fall-back (repeated/hour key ambiguity) and compare old vs new aggregate outputs for fixtures.

## 4. Importer / startup behavior (summary of rules to encode)

- CLI: `pizza-son migrate --data <dir> --db <file>` with `--dry-run`, plus `--skip-bad-lines` per requirements.
- Never modify/move/delete legacy source files. Never overwrite an existing DB. Build a temporary DB, run goose migrations, import, verify counts/totals and reconciliation, then rename temp DB into place only if verification passes; dry-run builds/verifies temp and removes it without touching target.
- Bot does not import on startup: if legacy files exist and DB has no completed `import_runs` row, refuse to start and print the migrate command.
- Stream JSONL files line by line with a long-line-capable scanner (logs, activity events, place events); report bad line with file and line number; fail unless `--skip-bad-lines`.
- Verify `LogEntry.Timestamp` as Unix ms from code and data (confirmed above).
- Platform/channel derivation: use explicit event platform where present (`ActivityEvent`); otherwise Twitch names -> `twitch`; numeric snowflake-like channel keys/filenames -> `discord` matching existing `IsDiscordChannel` convention (see open question re Fluxer). Twitch-only stores -> `twitch`; global/no-channel stores -> `global` with empty channel.
- Print per-file and per-channel summary: records read, inserted, skipped, old vs new totals; report negative/irreconcilable differences without clamping. Do not print webhook URLs/tokens/place salt/chat message contents unnecessarily.
- Importer tests use small synthetic fixtures covering `bert_counts`, missing fields, empty files, malformed lines, local day/hour keys, DST transitions, and old-vs-new stats equality.

## 5. Open questions / approvals needed before coding

1. **Numeric channel platform ambiguity (Discord vs Fluxer)**: `IsDiscordChannel` treats all 17–20 digit numeric keys as Discord; Fluxer uses Discord-like snowflake IDs too, and `--data` alone has no config to distinguish. Proposed default: classify numeric legacy channels as `discord` to match existing code/public-site filtering, unless explicit `ActivityEvent.platform` is present. Is that acceptable, or should we require/accept a config/mapping for Fluxer channels?
2. **Global records**: currency and mudwrestle are Twitch-only globals (proposed `platform='twitch'`, no channel); TM knowledge, votes, and place have no legacy platform/channel (proposed `platform='global'`, `channel=''`). Confirm this convention or whether to omit platform/channel on global tables.
3. **Markov `.bin` and RNN files**: proposed migrate markov ngram gob bytes into `markov_ngrams` BLOB (so no mutable file writes remain), while leaving RNN weights/vocab JSON as read-only model files. Confirm.
4. **7TV cache**: proposed migrate `data/7tv/*.json` into `emotes` table and keep `.txt` files untouched/ignored; confirm.
5. **Unreferenced legacy files**: `data/7tv/*.txt`, `data/bertcheck/old_stats.json`/`stats_borked.json`/`test_stats.json`, `internal/web/data/channel_settings.json`, and external `docs/quotes/*.md` snapshots: proposed leave untouched/report ignored, not import. Confirm no external tool still expects live updates to these paths (if public docs generator is still used, it should read SQLite or continue as separate generated output).
6. **Verification failure policy**: proposed importer fails with non-zero exit and leaves no target DB when any negative difference/irreconcilable aggregate or malformed line (without `--skip-bad-lines`) is found; positive surpluses go to baseline tables. Confirm fail-vs-warn expectation.
7. **Date-only legacy strings**: quotes `created_at` and TM knowledge `added_at` are YYYY-MM-DD labels, not instants; proposed keep as TEXT while all real timestamps use UTC Unix integer columns with unit suffix. Confirm.
