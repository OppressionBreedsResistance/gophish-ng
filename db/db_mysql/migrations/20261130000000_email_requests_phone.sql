-- +goose Up
-- email_requests embeds BaseRecipient, which gained a phone field with
-- smishing (20260511000000), but the column was only added to targets and
-- results. Without it every test email / preview insert fails.
ALTER TABLE email_requests ADD COLUMN phone varchar(255) DEFAULT '';

-- +goose Down
ALTER TABLE email_requests DROP COLUMN phone;
