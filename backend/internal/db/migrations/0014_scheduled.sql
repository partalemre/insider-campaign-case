-- A campaign may be approved for a later hour (BON-2). It waits as
-- "scheduled" until send_at; then campaign.StartDue writes its messages and
-- it is "sending". Nothing is in the queue before that moment.
--
-- Every statement can run twice: tests that take a database back to an
-- older state and migrate it again need not know this file.
ALTER TABLE campaigns DROP CONSTRAINT IF EXISTS campaigns_status_check;
ALTER TABLE campaigns ADD CONSTRAINT campaigns_status_check CHECK (status IN
    ('understanding', 'asking', 'chosen', 'writing', 'ready', 'scheduled', 'sending', 'done', 'failed'));
ALTER TABLE campaigns ADD COLUMN IF NOT EXISTS send_at timestamptz;
ALTER TABLE campaigns DROP CONSTRAINT IF EXISTS campaigns_scheduled_has_its_hour;
ALTER TABLE campaigns ADD CONSTRAINT campaigns_scheduled_has_its_hour CHECK (status <> 'scheduled' OR send_at IS NOT NULL);

-- While a campaign waits for its hour, what was approved stays what was
-- approved, whoever asks: its texts, the people of its list, its own words.
-- The functions of 0010 know only "sending" and "done"; these stand beside
-- them and leave them as they are.
--
-- A text cannot be written, changed or removed. Nobody can be put on the
-- list or taken off it; a row of the list may only be marked (dropped), as
-- the start does at the hour for whoever may no longer be sent a message.
CREATE OR REPLACE FUNCTION keep_the_texts_that_wait() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    waiting bigint;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        SELECT id INTO waiting FROM campaigns WHERE id = OLD.campaign_id AND status = 'scheduled';
    END IF;
    IF waiting IS NULL AND TG_OP <> 'DELETE' THEN
        SELECT id INTO waiting FROM campaigns WHERE id = NEW.campaign_id AND status = 'scheduled';
    END IF;
    IF waiting IS NOT NULL THEN
        RAISE EXCEPTION 'campaign % waits for its hour: its texts cannot change', waiting
            USING ERRCODE = 'restrict_violation';
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION keep_the_list_that_waits() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    waiting bigint;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        SELECT id INTO waiting FROM campaigns WHERE id = OLD.campaign_id AND status = 'scheduled';
    END IF;
    IF waiting IS NULL AND TG_OP <> 'DELETE' THEN
        SELECT id INTO waiting FROM campaigns WHERE id = NEW.campaign_id AND status = 'scheduled';
    END IF;
    IF waiting IS NULL THEN
        IF TG_OP = 'DELETE' THEN
            RETURN OLD;
        END IF;
        RETURN NEW;
    END IF;
    -- A mark on a row is the one change: the same person, the same channel.
    IF TG_OP = 'UPDATE' THEN
        IF ROW(NEW.campaign_id, NEW.customer_id, NEW.channel) IS NOT DISTINCT FROM ROW(OLD.campaign_id, OLD.customer_id, OLD.channel) THEN
            RETURN NEW;
        END IF;
    END IF;
    RAISE EXCEPTION 'campaign % waits for its hour: nobody is put on its list or taken off it', waiting
        USING ERRCODE = 'restrict_violation';
END $$;

DROP TRIGGER IF EXISTS texts_keep_what_waits ON texts;
CREATE TRIGGER texts_keep_what_waits BEFORE INSERT OR UPDATE OR DELETE ON texts
    FOR EACH ROW EXECUTE FUNCTION keep_the_texts_that_wait();
DROP TRIGGER IF EXISTS recipients_keep_what_waits ON recipients;
CREATE TRIGGER recipients_keep_what_waits BEFORE INSERT OR UPDATE OR DELETE ON recipients
    FOR EACH ROW EXECUTE FUNCTION keep_the_list_that_waits();

-- The campaign itself: from "scheduled" it goes on to "sending", or back to
-- "ready" (taken back, or its hour was missed), with the same words.
CREATE OR REPLACE FUNCTION keep_the_waiting_campaign() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status <> 'scheduled' THEN
        IF TG_OP = 'DELETE' THEN
            RETURN OLD;
        END IF;
        RETURN NEW;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'campaign % waits for its hour: it cannot be deleted', OLD.id
            USING ERRCODE = 'restrict_violation';
    END IF;
    IF NEW.status NOT IN ('scheduled', 'sending', 'ready')
        OR ROW(NEW.brief, NEW.plan, NEW.answers, NEW.version, NEW.listed_at, NEW.listed_version)
            IS DISTINCT FROM
           ROW(OLD.brief, OLD.plan, OLD.answers, OLD.version, OLD.listed_at, OLD.listed_version)
    THEN
        RAISE EXCEPTION 'campaign % waits for its hour: what was approved cannot change', OLD.id
            USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS campaigns_keep_what_waits ON campaigns;
CREATE TRIGGER campaigns_keep_what_waits BEFORE UPDATE OR DELETE ON campaigns
    FOR EACH ROW EXECUTE FUNCTION keep_the_waiting_campaign();
