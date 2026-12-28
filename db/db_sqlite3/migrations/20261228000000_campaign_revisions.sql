-- +goose Up
-- One row per launch, edit and resume, with the configuration used from that
-- moment on. A separate table, so older binaries simply ignore it.
CREATE TABLE IF NOT EXISTS "campaign_revisions" (
    "id" integer primary key autoincrement,
    "campaign_id" bigint NOT NULL,
    "user_id" bigint NOT NULL,
    "created_date" datetime NOT NULL,
    "action" varchar(32) NOT NULL,
    "config" text NOT NULL
);
CREATE INDEX IF NOT EXISTS "idx_campaign_revisions_campaign_id" ON "campaign_revisions" ("campaign_id");

-- +goose Down
DROP TABLE "campaign_revisions";
