-- +goose Up
CREATE TABLE random_maps (
    platform TEXT NOT NULL,
    channel TEXT NOT NULL,
    position INTEGER NOT NULL,
    entry TEXT NOT NULL,
    PRIMARY KEY (platform, channel, position)
);

-- +goose Down
DROP TABLE IF EXISTS random_maps;
