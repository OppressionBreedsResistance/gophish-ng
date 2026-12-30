-- +goose Up
-- When the personal data of a campaign was removed. Empty if it is still there.
ALTER TABLE campaigns ADD COLUMN personal_data_removed datetime(6);

-- +goose Down
ALTER TABLE campaigns DROP COLUMN personal_data_removed;
