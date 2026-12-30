-- +goose Up
-- Earlier versions kept the people of deleted groups and everybody who got a test
-- email. They also left rows of deleted campaigns behind.
DELETE FROM group_targets WHERE group_id NOT IN (SELECT id FROM `groups`);
DELETE FROM targets WHERE id NOT IN (SELECT target_id FROM group_targets WHERE target_id IS NOT NULL);
DELETE FROM results WHERE campaign_id NOT IN (SELECT id FROM campaigns);
DELETE FROM events WHERE campaign_id NOT IN (SELECT id FROM campaigns);
DELETE FROM mail_logs WHERE campaign_id NOT IN (SELECT id FROM campaigns);
DELETE FROM campaign_revisions WHERE campaign_id NOT IN (SELECT id FROM campaigns);
DELETE FROM email_requests;

-- +goose Down
-- What was deleted can't be brought back.
SELECT 1;
