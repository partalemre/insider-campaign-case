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
CREATE INDEX IF NOT EXISTS messages_by_address ON messages (campaign_id, channel, address);
