-- After the approval the database itself refuses a change to what was
-- approved, whoever asks: the texts, the list, and the campaign's own words.
-- The worker sends the text it finds, so a text changed behind the approval
-- would be a text nobody read.
CREATE FUNCTION keep_what_was_approved() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    approved bigint;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        SELECT id INTO approved FROM campaigns WHERE id = OLD.campaign_id AND status IN ('sending', 'done');
    END IF;
    IF approved IS NULL AND TG_OP <> 'DELETE' THEN
        SELECT id INTO approved FROM campaigns WHERE id = NEW.campaign_id AND status IN ('sending', 'done');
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

CREATE TRIGGER texts_keep_what_was_approved BEFORE INSERT OR UPDATE OR DELETE ON texts
    FOR EACH ROW EXECUTE FUNCTION keep_what_was_approved();
CREATE TRIGGER recipients_keep_what_was_approved BEFORE INSERT OR UPDATE OR DELETE ON recipients
    FOR EACH ROW EXECUTE FUNCTION keep_what_was_approved();

-- The campaign itself: once it is being sent it only goes on to "done".
CREATE FUNCTION keep_the_approved_campaign() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status NOT IN ('sending', 'done') THEN
        IF TG_OP = 'DELETE' THEN
            RETURN OLD;
        END IF;
        RETURN NEW;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'campaign % was approved: it can no longer be deleted', OLD.id
            USING ERRCODE = 'restrict_violation';
    END IF;
    IF NEW.status NOT IN ('sending', 'done')
        OR (OLD.status = 'done' AND NEW.status <> 'done')
        OR ROW(NEW.brief, NEW.plan, NEW.answers, NEW.version, NEW.approved_version, NEW.approved_at, NEW.listed_at, NEW.listed_version, NEW.repeat)
            IS DISTINCT FROM
           ROW(OLD.brief, OLD.plan, OLD.answers, OLD.version, OLD.approved_version, OLD.approved_at, OLD.listed_at, OLD.listed_version, OLD.repeat)
    THEN
        RAISE EXCEPTION 'campaign % was approved: what was approved can no longer change', OLD.id
            USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER campaigns_keep_the_approved BEFORE UPDATE OR DELETE ON campaigns
    FOR EACH ROW EXECUTE FUNCTION keep_the_approved_campaign();
