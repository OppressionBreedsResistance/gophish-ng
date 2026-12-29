-- +goose Up
-- The keys submitted passwords are encrypted with. What decrypts them, the
-- read code, is only known to the user.
CREATE TABLE IF NOT EXISTS read_keys (
    id bigint NOT NULL AUTO_INCREMENT PRIMARY KEY,
    user_id bigint NOT NULL,
    public_key varchar(64) NOT NULL,
    created_date datetime(6) NOT NULL
);
-- Large submissions don't fit into 64 kB, and encrypted ones even less.
ALTER TABLE `events` MODIFY COLUMN details MEDIUMBLOB;

-- +goose Down
ALTER TABLE `events` MODIFY COLUMN details BLOB;
DROP TABLE read_keys;
