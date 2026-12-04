-- compaction: the summary that stands in for a conversation's messages before summary_before (a message id), and how
-- many tokens of context the conversation used at its last model call
ALTER TABLE sessions ADD COLUMN summary text NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN summary_before bigint NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN context_tokens int NOT NULL DEFAULT 0;
