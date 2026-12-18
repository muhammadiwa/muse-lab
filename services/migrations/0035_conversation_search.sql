-- +migrate Up
-- M8-A: conversation full-text search. Mirrors the knowledge pattern
-- (0032): generated tsvector + GIN. Agent replies are NOT messages rows;
-- their text lives in task_runs.result_summary, so that column is indexed
-- too, plus tasks (title/description/prompt) and non-agent workflow step
-- results (MCP/condition nodes have no task_run_id; agent steps duplicate
-- task_runs.result_summary and are filtered out at query time).

ALTER TABLE messages ADD COLUMN search tsvector
    GENERATED ALWAYS AS (to_tsvector('simple', coalesce(content, ''))) STORED;
CREATE INDEX idx_messages_search ON messages USING gin (search);

ALTER TABLE task_runs ADD COLUMN search tsvector
    GENERATED ALWAYS AS (to_tsvector('simple', coalesce(result_summary, ''))) STORED;
CREATE INDEX idx_task_runs_search ON task_runs USING gin (search);

ALTER TABLE tasks ADD COLUMN search tsvector
    GENERATED ALWAYS AS (to_tsvector('simple',
        coalesce(title, '') || ' ' || coalesce(description, '') || ' ' ||
        coalesce(input->>'prompt', ''))) STORED;
CREATE INDEX idx_tasks_search ON tasks USING gin (search);

ALTER TABLE workflow_run_steps ADD COLUMN search tsvector
    GENERATED ALWAYS AS (to_tsvector('simple',
        coalesce(name, '') || ' ' || coalesce(result_summary, ''))) STORED;
CREATE INDEX idx_workflow_run_steps_search ON workflow_run_steps USING gin (search);

-- +migrate Down
DROP INDEX idx_workflow_run_steps_search;
ALTER TABLE workflow_run_steps DROP COLUMN search;
DROP INDEX idx_tasks_search;
ALTER TABLE tasks DROP COLUMN search;
DROP INDEX idx_task_runs_search;
ALTER TABLE task_runs DROP COLUMN search;
DROP INDEX idx_messages_search;
ALTER TABLE messages DROP COLUMN search;
