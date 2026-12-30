-- A campaign whose audience is known now waits for the marketer: the texts
-- are written only when they ask for them. That is a state of its own,
-- "chosen", between "understanding" and "writing".
ALTER TABLE campaigns DROP CONSTRAINT campaigns_status_check;
ALTER TABLE campaigns ADD CONSTRAINT campaigns_status_check CHECK (status IN
    ('understanding', 'asking', 'chosen', 'writing', 'ready', 'sending', 'done', 'failed'));
