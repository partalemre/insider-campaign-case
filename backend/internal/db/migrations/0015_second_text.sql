-- A campaign may have a second text on each channel beside the first one:
-- another version of it for an A/B test (variant B). The first one is
-- language 'tr', variant 'A', as every text was until now.
ALTER TABLE texts
    ADD COLUMN second boolean NOT NULL GENERATED ALWAYS AS (variant <> 'A' OR language <> 'tr') STORED,
    -- The first text as it stood when the second was written for it, or when
    -- the marketer said that the second fits it: with another first text by
    -- now, the second is out of date and nothing is approved.
    ADD COLUMN made_for jsonb;

-- Who gets the second text, for the whole list at once and for a person on
-- both channels alike. It is written with the list, so what the marketer
-- reads is what the approval sends; a message then keeps its own text_id.
ALTER TABLE recipients ADD COLUMN second boolean NOT NULL DEFAULT false;
