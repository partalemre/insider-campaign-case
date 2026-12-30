-- What the requests to the model cost, a day at a time (by the calendar of
-- Istanbul): the day's limit is asked of this table before every request.
CREATE TABLE spend (
    day        date PRIMARY KEY,
    micro_usd  bigint NOT NULL DEFAULT 0,
    requests   integer NOT NULL DEFAULT 0,
    tokens_in  bigint NOT NULL DEFAULT 0,
    tokens_out bigint NOT NULL DEFAULT 0
);

-- The answers as they were before the marketer's last word. When the plan
-- cannot be made again with that word, the list goes back to this and the
-- proposal they had stays on the screen.
ALTER TABLE campaigns ADD COLUMN answers_before jsonb;
