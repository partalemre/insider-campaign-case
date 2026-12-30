-- What is read is what goes out, and an approval passes once.

-- The list of recipients, frozen when the texts are ready. An approval sends
-- to people of this list only. `dropped` says why somebody on it got no
-- message at the approval after all; '' until then, and for those who got one.
CREATE TABLE recipients (
    campaign_id bigint NOT NULL REFERENCES campaigns,
    customer_id bigint NOT NULL REFERENCES customers,
    channel     text NOT NULL CHECK (channel IN ('sms', 'email')),
    dropped     text NOT NULL DEFAULT '',
    PRIMARY KEY (campaign_id, customer_id, channel)
);

ALTER TABLE campaigns
    -- When the list was frozen, and for which version of the campaign.
    ADD COLUMN listed_at timestamptz,
    ADD COLUMN listed_version integer,
    -- What the marketer chose at the approval for the people who were already
    -- sent the same message by another campaign: not to them, or to them too.
    ADD COLUMN repeat text NOT NULL DEFAULT '' CHECK (repeat IN ('', 'skip', 'send'));
