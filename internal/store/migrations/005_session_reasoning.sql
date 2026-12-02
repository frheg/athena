-- the reasoning effort a conversation picked (none ... max); '' = the configured default
ALTER TABLE sessions ADD COLUMN reasoning text NOT NULL DEFAULT '';
