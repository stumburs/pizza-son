-- +goose Up
-- Residual between a legacy user's stored total counters and the sum of their
-- per-bert records. This keeps old totals exact even when legacy data is
-- internally inconsistent, without inventing raw activations.
CREATE TABLE bert_baseline_user_totals (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    username TEXT NOT NULL,
    activations INTEGER NOT NULL DEFAULT 0,
    zazas INTEGER NOT NULL DEFAULT 0,
    zaza_ls INTEGER NOT NULL DEFAULT 0,
    double_zazas INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (platform, channel, username)
);

-- +goose Down
DROP TABLE IF EXISTS bert_baseline_user_totals;
