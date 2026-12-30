-- Which of two views of a campaign is the newer one. The screen gets views
-- from two sides, the live stream and the answers to its own requests, and
-- they can arrive out of order: without a number to compare, an older view
-- was put over a newer one (seen once in 32 runs of a browser test).
--
-- rev goes up with every change to the campaign's row, whoever makes it and
-- however: the database counts, so no statement can forget to.
ALTER TABLE campaigns ADD COLUMN rev bigint NOT NULL DEFAULT 0;

CREATE FUNCTION count_the_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.rev := OLD.rev + 1;
    RETURN NEW;
END $$;

CREATE TRIGGER campaigns_count_the_change BEFORE UPDATE ON campaigns
    FOR EACH ROW EXECUTE FUNCTION count_the_change();
