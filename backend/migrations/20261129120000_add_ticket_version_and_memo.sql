-- +goose Up
ALTER TABLE tickets
  ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  ADD COLUMN version INTEGER NOT NULL DEFAULT 1,
  ADD COLUMN memo TEXT NOT NULL DEFAULT '';

UPDATE tickets SET updated_at = created_at;

-- +goose Down
ALTER TABLE tickets
  DROP COLUMN memo,
  DROP COLUMN version,
  DROP COLUMN updated_at;
