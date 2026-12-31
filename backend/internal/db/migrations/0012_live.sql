-- What the screen reads while a campaign is being sent, and a seventh state.

-- "purchased": the brief asked for people who did not buy, and this person
-- bought between the approval and the moment their message was due. It was
-- not sent, and is counted apart from the messages that failed.
ALTER TABLE messages DROP CONSTRAINT messages_status_check;
ALTER TABLE messages ADD CONSTRAINT messages_status_check CHECK (status IN
    ('queued', 'retrying', 'unknown', 'sent', 'failed', 'consent_withdrawn', 'purchased'));

ALTER TABLE messages
    -- Why the message is in its state, as a word the screen has a sentence
    -- for; '' when there is nothing to say (queued, sent). What the provider
    -- or the check said in full stays in error.
    ADD COLUMN reason text NOT NULL DEFAULT '';

-- How many messages of a campaign went out in each of the last seconds.
CREATE INDEX messages_sent ON messages (campaign_id, sent_at) WHERE sent_at IS NOT NULL;

-- A worker writes here every few seconds that it is alive. When the newest
-- sign is old while messages wait, the screen says that nobody is sending.
CREATE TABLE workers (
    id      uuid PRIMARY KEY,
    seen_at timestamptz NOT NULL
);
