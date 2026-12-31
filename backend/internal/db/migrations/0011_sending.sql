-- Sending that survives a provider that fails, a worker that dies and a
-- connection that breaks: tries are counted, a message that may have gone out
-- is marked, and the rate and the pauses of a channel are one row that every
-- worker reads and writes.
--
-- Every statement can run on a database that already has what it adds.

ALTER TABLE messages
    -- How many tries were started. It is counted in the database right
    -- before the request goes out, so a worker that dies in the middle of a
    -- try has used it.
    ADD COLUMN IF NOT EXISTS attempts integer NOT NULL DEFAULT 0,
    -- True from the moment a try starts until it is known that the provider
    -- did not take the message in it. A message in doubt is never called
    -- "failed" before the provider was asked.
    ADD COLUMN IF NOT EXISTS doubt boolean NOT NULL DEFAULT false,
    -- A message that waits for its next try is not taken before this moment.
    ADD COLUMN IF NOT EXISTS next_try_at timestamptz;

-- What a worker takes next on a channel, and whether a campaign still has a
-- message that is not finished.
CREATE INDEX IF NOT EXISTS messages_waiting ON messages (channel, created_at, id) WHERE status IN ('queued', 'retrying');
CREATE INDEX IF NOT EXISTS messages_open ON messages (campaign_id) WHERE status IN ('queued', 'retrying');

-- One row for each channel: how fast it may send and whether it is open.
-- Every worker asks this row right before every request, so the rate is one
-- rate however many workers run, and a pause holds for all of them.
CREATE TABLE IF NOT EXISTS channels (
    channel      text PRIMARY KEY CHECK (channel IN ('sms', 'email')),
    -- The pace: requests in a second. The limit of the provider is 100; the
    -- rest is room for requests that arrive closer together than they left.
    per_second   integer NOT NULL DEFAULT 80 CHECK (per_second BETWEEN 1 AND 100),
    -- The moment the next request may go out. It only moves forward from the
    -- database's clock, one step for one request: time in which nothing was
    -- sent is not saved up, so a clock that jumps ahead gives nothing away.
    next_slot    timestamptz NOT NULL DEFAULT now(),
    -- Closed until this moment. Empty: not closed.
    paused_until timestamptz,
    -- Why the channel is or was closed, for the screen: '' (it works),
    -- 'asked' (the provider asked to wait), 'down' (it fails or cannot be
    -- reached), 'refused' (401 or 403), 'retry_after' (it asked to wait in a
    -- way that cannot be followed). While this is not '' only one message at
    -- a time goes out, to try the provider; the first that is answered well
    -- opens the channel.
    reason       text NOT NULL DEFAULT '' CHECK (reason IN ('', 'asked', 'down', 'refused', 'retry_after')),
    -- What the provider said, in words.
    detail       text NOT NULL DEFAULT '',
    -- The one message that tries a closed channel is on its way until then.
    probe_until  timestamptz,
    -- Failures in a row, and pauses in a row: each pause is longer.
    failures     integer NOT NULL DEFAULT 0,
    pauses       integer NOT NULL DEFAULT 0,
    -- Grows with every pause. A request that left before the pause began
    -- carries the old number, and its result does not open the channel.
    epoch        bigint NOT NULL DEFAULT 0,
    -- The requests that are on their way: the id of each message and the
    -- moment by which its answer must have come. Requests that left apart
    -- can arrive together, so at most most_flying are on their way at once,
    -- however many workers send. An entry whose moment is over counts no
    -- more: a worker that died takes no place for long.
    flying       jsonb NOT NULL DEFAULT '{}',
    most_flying  integer NOT NULL DEFAULT 12 CHECK (most_flying >= 1),
    -- What the provider can see in one of its seconds is the pace, the five
    -- requests that may leave ahead of their moment, and those on their way.
    -- The database itself keeps that sum at the provider's limit.
    CONSTRAINT never_above_the_limit CHECK (per_second + 5 + most_flying <= 100)
);
INSERT INTO channels (channel) VALUES ('sms'), ('email') ON CONFLICT DO NOTHING;
