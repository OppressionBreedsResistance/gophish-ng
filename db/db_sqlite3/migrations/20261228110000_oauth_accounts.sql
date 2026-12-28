-- +goose Up
-- Sending through, and watching the mailbox of, Google and Microsoft accounts.
-- An empty auth_type is a username and password, like all that exist so far.
ALTER TABLE smtp ADD COLUMN auth_type varchar(32) NOT NULL DEFAULT '';
ALTER TABLE smtp ADD COLUMN oauth_client_id varchar(255) NOT NULL DEFAULT '';
ALTER TABLE smtp ADD COLUMN oauth_client_secret varchar(255) NOT NULL DEFAULT '';
ALTER TABLE smtp ADD COLUMN oauth_tenant varchar(255) NOT NULL DEFAULT '';
ALTER TABLE imap ADD COLUMN auth_type varchar(32) NOT NULL DEFAULT '';
ALTER TABLE imap ADD COLUMN oauth_client_id varchar(255) NOT NULL DEFAULT '';
ALTER TABLE imap ADD COLUMN oauth_client_secret varchar(255) NOT NULL DEFAULT '';
ALTER TABLE imap ADD COLUMN oauth_tenant varchar(255) NOT NULL DEFAULT '';
-- kind is what the account is used for: "smtp" with the ID of the sending
-- profile as owner_id, or "imap" with the ID of the user.
CREATE TABLE IF NOT EXISTS oauth_grants (
    kind varchar(16) NOT NULL,
    owner_id integer NOT NULL,
    account varchar(255) NOT NULL,
    refresh_token text NOT NULL,
    access_token text NOT NULL,
    expiry datetime NOT NULL,
    PRIMARY KEY (kind, owner_id)
);

-- +goose Down
DROP TABLE oauth_grants;
ALTER TABLE imap DROP COLUMN oauth_tenant;
ALTER TABLE imap DROP COLUMN oauth_client_secret;
ALTER TABLE imap DROP COLUMN oauth_client_id;
ALTER TABLE imap DROP COLUMN auth_type;
ALTER TABLE smtp DROP COLUMN oauth_tenant;
ALTER TABLE smtp DROP COLUMN oauth_client_secret;
ALTER TABLE smtp DROP COLUMN oauth_client_id;
ALTER TABLE smtp DROP COLUMN auth_type;
