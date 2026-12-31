-- The guard of the approved texts and list (0010) read the campaign's
-- status without holding its row. A change that came while an approval was
-- still open saw "ready", passed, and was what went out under an approval
-- that never saw it. Now the guard holds the campaign's row while it looks:
-- it waits for an approval that is under way, and then sees what it decided.
-- The app's own changes take the campaign's row first, so they wait nowhere
-- new. The rule itself is the same.
CREATE OR REPLACE FUNCTION keep_what_was_approved() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    approved bigint;
    status text;
BEGIN
    -- The row is locked first and its status read afterwards: a condition
    -- on the status in the same statement would be tested before the lock,
    -- on the row as it was, and a row that does not pass is not locked.
    IF TG_OP <> 'INSERT' THEN
        SELECT c.status INTO status FROM campaigns c WHERE c.id = OLD.campaign_id FOR SHARE;
        IF status IN ('sending', 'done') THEN
            approved := OLD.campaign_id;
        END IF;
    END IF;
    IF approved IS NULL AND TG_OP <> 'DELETE' THEN
        SELECT c.status INTO status FROM campaigns c WHERE c.id = NEW.campaign_id FOR SHARE;
        IF status IN ('sending', 'done') THEN
            approved := NEW.campaign_id;
        END IF;
    END IF;
    IF approved IS NOT NULL THEN
        RAISE EXCEPTION 'campaign % was approved: its % can no longer change', approved, TG_TABLE_NAME
            USING ERRCODE = 'restrict_violation';
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END $$;

-- "The same message" across campaigns is asked by the number or address too
-- (approve.go, earlier): two people who share a phone, in two campaigns.
-- The address comes first. With the campaign first, a planner whose numbers
-- are from before the tables filled (the first minutes of an installation)
-- took this index for the question by customer as well, on its first two
-- columns, and read every message of the earlier campaign for every person
-- of the list: a second for one view instead of four hundredths.
CREATE INDEX IF NOT EXISTS messages_by_address ON messages (address, campaign_id, channel);

-- The places of the requests on their way (channels.flying) end by the
-- clock, so that a worker that died keeps none. A clock that jumps ahead by
-- more than their ten seconds empties the list while those requests are
-- still out, and as many again may leave: with 80 a second and 12 places a
-- reviewer saw 104 messages arrive in one second, with six workers. The
-- sum the database keeps at 100 now counts the places twice, and the pace
-- is set so that it holds: 70 + 5 + 2 x 12 = 99.
UPDATE channels SET per_second = 70, most_flying = 12;
ALTER TABLE channels ALTER COLUMN per_second SET DEFAULT 70, ALTER COLUMN most_flying SET DEFAULT 12;
ALTER TABLE channels DROP CONSTRAINT never_above_the_limit,
    ADD CONSTRAINT never_above_the_limit CHECK (per_second + 5 + 2 * most_flying <= 100);
