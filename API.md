# pizza-son Web API Reference

This document lists every HTTP route served by the `pizza-son` web server
(`internal/web/server.go` and the other `internal/web/*.go` handlers), the
site page that uses it, and the caveats to know when consuming the API from a
separately hosted website or another machine.

The server only serves `/api/*` routes; the embedded website has been removed.

## Server & transport

- All routes are registered on one `http.ServeMux` in `internal/web/server.go`.
- Listen address comes from `PIZZA_SON_ADDR` (default `:8080`, all interfaces).
  From another machine use `http://<server-ip>:8080`.
- Plain HTTP. TLS is expected to be terminated by a reverse proxy.
- Every `/api/*` route is wrapped in `enableCORS`, which sends:
  - `Access-Control-Allow-Origin: *`
  - `Access-Control-Allow-Methods: GET, POST, OPTIONS`
  - `Access-Control-Allow-Headers: Content-Type, Authorization`
  - `OPTIONS` requests short-circuit with `200`.
- Responses are gzip-compressed when the client sends `Accept-Encoding: gzip`,
  except for `HEAD`, range requests, and streaming paths `/api/live` and
  `/api/place/stream` (SSE is passed through untouched).
- Non-API routes are not served (the site is hosted separately).

---

## Public API endpoints

All return JSON (`Content-Type: application/json`) unless noted. All are `GET`
unless marked `POST`.

### `GET /api/site/summary`

Used by `/` (`overview.js`). `Cache-Control: no-store`.

Whole-site summary built from config, Twitch live state, activity aggregates and
bert stats:

```jsonc
{
  "generated_at": "RFC3339 timestamp",
  "bot": {
    "name": "pizza_tm",          // Twitch user
    "prefix": "!",
    "twitch_channels": 0,
    "discord_channels": 0,
    "fluxer_channels": 0
  },
  "totals": {
    "channels": 0,
    "live_channels": 0,
    "streamed_seconds": 0,
    "messages": 0,
    "commands": 0,
    "listener_activations": 0,
    "unique_users": 0,
    "berts": 0
  },
  "channels": [
    {
      "name": "channel_login",
      "platform": "twitch",
      "live": false,
      "title": "...",          // present when live
      "game": "...",           // present when live
      "viewers": 0,            // present when live
      "thumbnail": "...",      // present when live
      "started_at": "RFC3339", // present when live
      "uptime_seconds": 0,     // present when live
      "messages": 0,
      "commands": 0,
      "listeners": 0,
      "users": 0,
      "berts": 0,
      "streamed_seconds": 0
    }
  ],
  "top_commands": [{ "name": "...", "count": 0 }],   // top 8
  "top_listeners": [{ "name": "...", "count": 0 }],  // top 8
  "top_berts": [{ "name": "...", "count": 0 }]       // top 8
}
```

Channels are sorted live-first, then messages desc, berts desc, name asc.

### `GET /api/global`

Used by `/bertstats` and `/bertle`. Global bert statistics across all non-Discord
channels.

```jsonc
{
  "total_activations": 0,     // matches the milestone counter source of truth
  "total_zazas": 0,
  "total_zaza_ls": 0,
  "total_double_zazas": 0,
  "channel_count": 0,
  "channel_totals": { "<channel>": 0 },
  "users": { "<username>": 0 },
  "berts": { "<bert>": 0 },
  "hourly_timeline": { "<hour>": 0 },
  "first_person_per_bert": {
    "<channel>": { "<bert>": { "user": "...", "timestamp": "RFC3339" } }
  },
  "goldenzazabert_hall": [
    { "username": "...", "channel": "...", "timestamp": "RFC3339" }
  ]
}
```

### `GET /api/channel?name=<channel>`

Used by `/bertstats`, `/bertle`, `/vote`. Channel name is lowercased.
`400` if `name` missing, `404` if channel unknown.

```jsonc
{
  "channel": "...",
  "total_activations": 0,
  "total_zazas": 0,
  "total_zaza_ls": 0,
  "total_double_zazas": 0,
  "active_berts": ["..."],         // configured berts for the channel
  "users": { "<username>": 0 },
  "berts": { "<bert>": 0 },
  "daily_timeline": { ... },
  "hourly_timeline": { ... },
  "first_person_per_bert": {
    "<bert>": { "user": "...", "timestamp": "RFC3339" }
  },
  "goldenzazabert_events": [ ... ]
}
```

### `GET /api/user?name=<username>`

Used by `/bertstats`. Username lowercased. `400` if missing, `404` if the user
has no berts in any channel.

```jsonc
{
  "username": "...",
  "global_total": 0,
  "global_zazas": 0,
  "global_zaza_ls": 0,
  "global_double_zazas": 0,
  "channels": {
    "<channel>": {
      "total": 0,
      "total_zazas": 0,
      "total_zaza_ls": 0,
      "total_double_zazas": 0,
      "daily_timeline": { ... },
      "hourly_timeline": { ... },
      "collected": {
        "<bert>": {
          "count": 0,
          "zaza_count": 0,
          "zaza_l_count": 0,
          "double_zaza_count": 0,
          "first_seen": "RFC3339",
          "last_seen": "RFC3339"
        }
      },
      "missing": ["<bert>", ...]
    }
  }
}
```

### `GET /api/emotes?channel=<channel>`

Used by `/bertstats`, `/bertle`, `/vote`. Returns an array of 7TV emote objects
from `services.SevenTVServiceInstance.GetEmotes(channel)`. `400` if `channel`
missing.

### `GET /api/quotes`

Used by `/quotes`. `Cache-Control: no-store`. Reads `data/quotes/*.json` on
every request (Discord channels skipped), pairs each channel with emotes from
`data/7tv/<channel>.json`, and returns:

```jsonc
{
  "generated_at": "RFC3339",
  "total": 0,
  "channels": [
    {
      "name": "...",
      "count": 0,
      "quotes": [
        {
          "number": 1,
          "text": "plain text",
          "html": "escaped HTML with <img class=\"emote\"> for 7TV emotes",
          "added_by": "...",
          "created_at": "..."
        }
      ]
    }
  ]
}
```

Channels sorted by quote count desc, then name asc.

### `POST /api/tickets`

Used by `/submit`. Creates a Trello card in the configured `[trello]` list.
Body `{ "name": "...", "type": "Idea" | "Issue", "description": "...", "website": "" }`.
`name` is required (max 50 characters), `description` is required (max 2000
characters), and `website` is a hidden honeypot field that must stay empty.
Returns `201` with `{ "ok": true, "message": "..." }`. Returns `503` when
Trello settings are not configured, `429` when rate limited, and `400` for
validation failures.

### `GET /api/docs`

Used by `/docs`. `Cache-Control: no-store`. Built live from the command
registry.

```jsonc
{
  "generated_at": "RFC3339",
  "prefix": "!",
  "total_commands": 0,
  "total_listeners": 0,
  "commands": [
    {
      "name": "AI",                 // category name, fixed order: AI, Currency,
                                    // Fun, Games, Moderation, Quotes, Utility,
                                    // Uncategorized
      "commands": [
        {
          "name": "...",
          "description": "...",
          "usage": "...",
          "permission": "Everyone",
          "cooldown": "optional string",
          "examples": [{ "input": "...", "output": "..." }]
        }
      ]
    }
  ],
  "listeners": [
    {
      "name": "...",
      "description": "...",
      "permission": "...",
      "cooldown": "optional",
      "passive": false
    }
  ],
  "permission_levels": [{ "name": "...", "description": "..." }]
}
```

`commands` is an array of category objects; each contains its sorted commands.

### `GET /api/vote/results`

Used by `/vote`.

```jsonc
{
  "total_ballots": 0,
  "totals": { "<name>": 0 },        // Borda points
  "appearances": { "<name>": 0 },
  "voters": ["..."]
}
```

### `POST /api/vote/submit`

Used by `/vote`. Body:

```json
{ "voter": "name", "ranking": ["best", "second", "..."] }
```

- Ranking max 32 names; at least 2 distinct non-empty names; voter required
  (max 40 chars).
- `201` with the stored ballot `{ voter, ranking, timestamp }`.
- `400` on bad JSON, invalid ballot, or duplicate name in ranking.
- Ballots persist to `data/votes.json`.

### `GET /api/live` (SSE)

Used by `/bertstats`. Server-Sent Events stream of `BertUnlockEvent`:

```jsonc
{
  "username": "...",
  "channel": "...",
  "bert": "...",
  "emote_id": "optional",
  "emote_ids": ["optional"],
  "is_zaza": false,
  "is_zaza_l": false
}
```

Keepalive comment every 20s. Not gzip-compressed.

### Activity endpoints (present but unused by current UI)

- `GET /api/activity/global` — global activity stats (`messages`, `commands`,
  `listeners`, users, usage maps; see `services.GlobalActivityStats`).
- `GET /api/activity/channel?name=<channel>` — `400` if missing, `404` if not
  found. Returns `{ channel, platform, messages, commands, listeners, command_usage, listener_usage, users }`.
- `GET /api/activity/user?name=<user>` — `400` if missing, `404` if not found.

---

## Place (pixel canvas) API

Uses an HttpOnly cookie `pizza_place_id` (created automatically on first
request, 2-year MaxAge, `SameSite=Lax`, `Secure` behind HTTPS). The cookie
identifies the visitor; a secret cookie is hashed into a public user ID.
Cooldown is enforced per user and per client IP.

Errors use `{ "error": "<code>", "message": "..." }` with `Cache-Control: no-store`.
`place.Palette` and dimensions (`place.Width`, `place.Height`) are defined in
`internal/place/place.go`.

### `GET /api/place/me`

Used by `/place`. `credentials: "same-origin"` in current JS.

```jsonc
{
  "user": { /* store.UserInfo(userID) */ },
  "palette": [ /* place.Palette */ ],
  "canvas": { "width": 0, "height": 0, "revision": 0 },
  "cooldown_ms": 0,
  "server_time_ms": 0,
  "next_place_at_ms": 0
}
```

### `POST /api/place/name`

Not used by current UI. Body `{ "name": "..." }`. `400` on invalid name.
Response: `{ "user": {...}, "server_time_ms": 0 }`.

### `POST /api/place/pixel`

Used by `/place`. Body `{ "x": 0, "y": 0, "color": 0 }`.

- `201`: `{ "event": {...}, "revision": 0, "next_place_at_ms": 0, "server_time_ms": 0 }`
- `429` on cooldown, with `Retry-After` header (seconds) and body:
  `{ "error": "cooldown", "message": "...", "next_place_at_ms": 0, "server_time_ms": 0, "retry_after_ms": 0 }`
- `400` invalid pixel/body.

### `GET /api/place/stats`

Not used by current UI. Returns `place.Store.Stats()`.

### `GET /api/place/canvas.png`

Used by `/place`. Returns `image/png` of the canvas. Sends `ETag` (`W/"place-<rev>"`),
`X-Place-Revision`, `Cache-Control: no-store`, and
`Access-Control-Expose-Headers: X-Place-Revision, ETag`. Supports
`If-None-Match` → `304 Not Modified`.

### `GET /api/place/stream` (SSE)

Used by `/place` via `EventSource`. Events are `data: <json>` where the JSON is
a `place.StreamMessage`. First event is a `hello` with `revision`,
`server_time_ms`, `next_place_at_ms`; subsequent events are pixel updates. The
stream also echoes the user's next-place info when applicable. Keepalive
comment every 20s. Not gzip-compressed.

---

## Panel API (Twitch OAuth + channel settings)

Authentication:
- Current frontend uses `/api/auth/login` to get the Twitch client ID, redirects
  to `https://id.twitch.tv/oauth2/authorize`, then posts the resulting token to
  `/api/auth/callback`.
- On success the server sets HttpOnly cookie `panel_session` (24h, `Path=/`,
  `SameSite=Lax`, not `Secure` even behind HTTPS as currently written) and
  returns the session token.
- Protected routes accept the cookie, or an `X-Panel-Session: <token>` header.
  They return `401` ("Unauthorized"/"Session expired") without a valid session.
- Note: `Access-Control-Allow-Headers` only lists `Content-Type, Authorization`,
  so cross-origin browser requests using `X-Panel-Session` need that header
  added to CORS; cookies won't be sent cross-origin either. Same-origin proxy
  is the simplest path.
- Only users who are bot moderators (`[bot].moderators`) or the broadcaster of
  a configured channel get access. Non-config-mods only get their own channel;
  config mods get all configured channels.

### `GET /api/auth/login`

Returns `{ "client_id": "<twitch client id>" }`.

### `POST /api/auth/callback`

Body `{ "token": "<twitch user access token>", "redirect": "..." }` (`redirect`
currently unused). Validates the token against Twitch Helix
`GET https://api.twitch.tv/helix/users`. On success returns:

```json
{ "token": "<session token>", "username": "...", "display_name": "...", "channels": ["..."] }
```

`400` missing token, `401` invalid token, `403` not a moderator of any channel.

### `GET /api/auth/me` (auth)

Returns `{ "username": "...", "display_name": "...", "channels": ["..."] }`.

### `POST /api/auth/logout` (auth)

Destroys the session and clears the cookie. Returns `200`.

### `GET /api/panel/commands?channel=<channel>` (auth)

Channel must be in the session's channels (`400` otherwise). Returns an array:

```json
[{ "name": "cmd", "description": "...", "enabled": true, "can_disable": true }]
```

Commands in `commands.ProtectedCommands` have `can_disable: false`.

### `GET /api/panel/listeners?channel=<channel>` (auth)

Same shape as commands:
`[{ "name": "...", "description": "...", "enabled": true, "can_disable": true }]`.
Protected listeners cannot be disabled.

### `POST /api/panel/save` (auth)

Body:

```json
{
  "channel": "...",
  "changes": [
    { "type": "command", "name": "...", "enable": true },
    { "type": "listener", "name": "...", "enable": false }
  ]
}
```

Protected commands/listeners are skipped when disabling. On success returns:

```json
{ "commands_updated": 0, "listeners_updated": 0 }
```

Also sends a chat announcement through the Twitch bot when anything changed.

### Quote management (auth)

All quote endpoints require a session and a `channel` from the session's
manageable channels. Quote numbers are 1-based and follow the channel's current
quote order; deleting or reordering renumbers the remaining quotes.

#### `GET /api/panel/quotes?channel=<channel>`

Returns:

```json
{
  "channel": "alpha",
  "count": 3,
  "quotes": [
    { "number": 1, "text": "...", "added_by": "...", "created_at": "2026-01-01" }
  ]
}
```

#### `POST /api/panel/quotes/add`

Body `{ "channel": "...", "text": "...", "added_by": "...", "created_at": "2026-01-01" }`.
`text` is required; `added_by` may be empty; `created_at` defaults to today.
Appends the quote and returns the created item with its `number`.

#### `POST /api/panel/quotes/update`

Body `{ "channel": "...", "number": 1, "text": "...", "added_by": "...", "created_at": "..." }`.
`text`, `added_by`, and `created_at` are optional; omitted fields keep their
current values. Returns the updated item. `400` if the number does not exist or
text is empty when supplied.

#### `POST /api/panel/quotes/delete`

Body `{ "channel": "...", "number": 1 }`. Returns
`{ "removed": 1, "remaining": <count> }`. `400` if the number does not exist.

#### `POST /api/panel/quotes/reorder`

Body `{ "channel": "...", "order": [3, 1, 2] }`. `order` must contain every
current quote number exactly once, listed in the desired new order. Returns the
updated quotes collection in the same shape as `GET /api/panel/quotes`. `400`
for missing, duplicate, or invalid numbers.

### `GET /api/panel/bert/overview?channel=<channel>` (auth)

```jsonc
{
  "channel": "...",
  "berts": ["..."],
  "total_activations": 0,
  "user_count": 0,
  "log_entries": 0,
  "log_starts": "RFC3339",  // omitted if none
  "log_ends": "RFC3339",    // omitted if none
  "users": [
    {
      "username": "...",
      "total": 0,
      "zazas": 0,
      "zaza_ls": 0,
      "double_zazas": 0,
      "last_seen": "RFC3339", // omitted if none
      "log_entries": 0
    }
  ]
}
```

Users sorted by username asc. `400` invalid/missing channel, `404` channel not
in bert data.

### `GET /api/panel/bert/user?channel=<channel>&user=<user>&limit=<n>` (auth)

`limit` default 50, max 500. Username lowercased. `400` invalid channel or
missing user, `404` channel or user not found.

```jsonc
{
  "username": "...",
  "total": 0,
  "zazas": 0,
  "zaza_ls": 0,
  "double_zazas": 0,
  "records": [
    {
      "bert": "...",
      "count": 0,
      "zazas": 0,
      "zaza_ls": 0,
      "double_zazas": 0,
      "first_seen": "RFC3339",
      "last_seen": "RFC3339"
    }
  ],
  "log": [
    {
      "bert": "...",
      "timestamp": "RFC3339",
      "is_zaza": false,
      "is_zaza_l": false,
      "double_zaza": false
    }
  ],
  "log_entries": 0,
  "channel_log_entries": 0,
  "log_starts": "RFC3339", // omitted if none
  "log_ends": "RFC3339"    // omitted if none
}
```

Records sorted by count desc then bert asc; log sorted newest first.

### `POST /api/panel/bert/purge` (auth)

Body:

```json
{
  "channel": "...",
  "user": "...",
  "from": "RFC3339",
  "until": "RFC3339",
  "partial": false,
  "approximate": false,
  "count": 0
}
```

`from` must be before `until`. `count <= 0` means unlimited. If `approximate`
is true, uses approximate purge. Returns:

```json
{
  "removed": 0,
  "removed_by_bert": {},
  "partial": false,
  "approximate": false,
  "user_removed": false,
  "warnings": [],
  "log_starts": "RFC3339" // omitted if none
}
```

Sends a chat announcement when `removed > 0`.

### `POST /api/panel/bert/delete-user` (auth)

Body `{ "channel": "...", "user": "..." }`. Removes the user completely from
the channel's bert data. Returns `{ "removed": <int> }` and announces in chat.

---

## Frontend → endpoint mapping

| Page | Endpoints used |
|---|---|
| `/` | `GET /api/site/summary` |
| `/bertstats` | `GET /api/global`, `GET /api/channel`, `GET /api/user`, `GET /api/emotes`, SSE `/api/live` |
| `/bertle` | `GET /api/global`, `GET /api/channel`, `GET /api/emotes` |
| `/quotes` | `GET /api/quotes` |
| `/docs` | `GET /api/docs` |
| `/vote` | `GET /api/vote/results`, `POST /api/vote/submit`, `GET /api/channel`, `GET /api/emotes` |
| `/place` | `GET /api/place/me`, `POST /api/place/pixel`, `GET /api/place/canvas.png`, SSE `/api/place/stream` |
| `/panel` | `GET /api/auth/login`, `POST /api/auth/callback`, `GET /api/auth/me`, `POST /api/auth/logout`, `GET /api/panel/commands`, `GET /api/panel/listeners`, `POST /api/panel/save`, `GET /api/panel/bert/overview`, `GET /api/panel/bert/user`, `POST /api/panel/bert/purge`, `POST /api/panel/bert/delete-user` |

## Caveats for a rewrite on another machine

- **State lives on the bot's machine**: `data/quotes/*.json`, `data/7tv/*.json`,
  `data/votes.json`, bert stats, activity data, and the place canvas are read
  from disk or in-memory in the running `pizza-son` process. The bot must be
  running for live endpoints to return data; the rewrite consumes this API.
- **SSE**: `/api/live` and `/api/place/stream` are long-lived streams; don't
  buffer them in a proxy. They have no auth.
- **Cookies / CORS**: CORS allows any origin but not credentials
  (`Access-Control-Allow-Credentials` is absent). `panel_session` and
  `pizza_place_id` are HttpOnly and `SameSite=Lax`, so cross-origin browser
  requests won't carry them. To use the panel or place API from a different
  origin either proxy through the same origin, or:
  - Panel: use `X-Panel-Session` and add it to `Access-Control-Allow-Headers`.
  - Place: requests need cookies, so a same-origin proxy (or server-side
    handling) is required for place writes; reads of `/api/place/canvas.png`
    work without auth but per-user cooldown still applies.
- **Place cooldown is IP-based** (`CF-Connecting-IP`, `X-Forwarded-For`,
  `X-Real-IP` trusted only when the direct peer is loopback/private/link-local
  or `PIZZA_SON_TRUST_PROXY=1`).
- **Panel auth** validates tokens against Twitch directly and needs
  `[twitch].client_id` configured; moderator access is checked against
  `[bot].moderators` and `[bot].channels`.
