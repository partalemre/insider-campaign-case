-- What the marketer answered, chose or accepted after the brief, in order.
-- The plan is made again from the brief and these each time they change.
ALTER TABLE campaigns ADD COLUMN answers jsonb NOT NULL DEFAULT '[]';
