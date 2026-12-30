-- A shop's own history: when a customer joined, and for every cart addition
-- and order its category, for an order also its amount in TL and whether it
-- was bought at a discount. The seed fills them; a customer or an event that
-- the seed did not write has none.
ALTER TABLE customers ADD COLUMN joined_on date;
ALTER TABLE customer_events
    ADD COLUMN category   text    NOT NULL DEFAULT '',
    ADD COLUMN amount     integer NOT NULL DEFAULT 0,
    ADD COLUMN discounted boolean NOT NULL DEFAULT false;
-- Which version of the seed is loaded. An installation made before this
-- file has the first: at its next start the seed brings it up to date.
ALTER TABLE installation ADD COLUMN seed_version integer NOT NULL DEFAULT 1;
