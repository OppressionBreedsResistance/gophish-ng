-- +goose Up
-- The keys submitted passwords are encrypted with. What decrypts them, the
-- read code, is only known to the user.
CREATE TABLE IF NOT EXISTS read_keys (
    id integer primary key autoincrement,
    user_id bigint NOT NULL,
    public_key varchar(64) NOT NULL,
    created_date datetime NOT NULL
);

-- +goose Down
DROP TABLE read_keys;
