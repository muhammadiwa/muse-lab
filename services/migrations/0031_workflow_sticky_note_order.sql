-- +migrate Up
-- Deterministic sticky-note ordering: notes replaced in one transaction
-- share created_at, so canvas z-order needs an explicit position.
ALTER TABLE workflow_sticky_notes
    ADD COLUMN sort_order int NOT NULL DEFAULT 0;

-- +migrate Down
ALTER TABLE workflow_sticky_notes DROP COLUMN sort_order;
