-- A sending can be stopped, once and for good. Every statement can run on a
-- database that already has what it adds.
--
-- stopped_at is the moment the marketer stopped it. From then on no request
-- of this campaign leaves (the gate of the worker reads it), the messages
-- that were never tried are "stopped" at once, and those that may have
-- reached the provider are asked about there: the provider took it, "sent";
-- it did not and now never will, "stopped". The campaign stays "sending"
-- until the last of them is settled, and then is "done" like any other, so
-- everything that guards an approved campaign guards a stopped one too.
ALTER TABLE campaigns ADD COLUMN IF NOT EXISTS stopped_at timestamptz;

-- The eighth state of a message: not sent, because the sending was stopped.
ALTER TABLE messages DROP CONSTRAINT messages_status_check;
ALTER TABLE messages ADD CONSTRAINT messages_status_check CHECK (status IN
    ('queued', 'retrying', 'unknown', 'sent', 'failed', 'consent_withdrawn', 'purchased', 'stopped'));

-- A stopped campaign does not start again: only a sending that was not
-- stopped can be, and the moment never changes afterwards.
CREATE OR REPLACE FUNCTION keep_a_stop() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.stopped_at IS DISTINCT FROM OLD.stopped_at AND (OLD.stopped_at IS NOT NULL OR OLD.status <> 'sending') THEN
        RAISE EXCEPTION 'campaign %: a sending is stopped once, while it is being sent, and never started again', OLD.id
            USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS campaigns_keep_a_stop ON campaigns;
CREATE TRIGGER campaigns_keep_a_stop BEFORE UPDATE ON campaigns
    FOR EACH ROW EXECUTE FUNCTION keep_a_stop();
