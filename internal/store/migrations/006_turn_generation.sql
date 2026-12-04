-- how many tokens the model generated in a turn (all rounds, thinking included) and the time it spent on them: the generation speed
ALTER TABLE turns ADD COLUMN gen_tokens int NOT NULL DEFAULT 0;
ALTER TABLE turns ADD COLUMN gen_ms double precision NOT NULL DEFAULT 0;
