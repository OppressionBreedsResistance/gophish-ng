-- +goose Up
-- Separate tables, so older binaries simply ignore them (and sign users in
-- with the password alone).
CREATE TABLE IF NOT EXISTS two_factors (
    user_id bigint NOT NULL PRIMARY KEY,
    secret varchar(64) NOT NULL,
    enabled boolean NOT NULL,
    last_step bigint NOT NULL
);
CREATE TABLE IF NOT EXISTS recovery_codes (
    id bigint NOT NULL AUTO_INCREMENT PRIMARY KEY,
    user_id bigint NOT NULL,
    hash varchar(64) NOT NULL
);

-- +goose Down
DROP TABLE two_factors;
DROP TABLE recovery_codes;
