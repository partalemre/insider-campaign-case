-- The first schema. Things that are hard to change later are here from the
-- start, also where no code fills them yet: all six message states, a text
-- as its own row (language and variant come later), the campaign version.

-- One row: the Istanbul calendar day of the first start. Every seeded event
-- is dated relative to it, so the dates never move on a later start.
CREATE TABLE installation (
    only_row     boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    installed_on date NOT NULL
);

CREATE TABLE customers (
    id         bigint PRIMARY KEY,
    first_name text,           -- some people have no name on record
    city       text NOT NULL,
    birth_date date NOT NULL,
    gender     text NOT NULL CHECK (gender IN ('female', 'male', 'unspecified')),
    phone      text,           -- not unique: people share a phone
    email      text
);

-- A consent is a row. No row means no record, and that is not a "yes".
CREATE TABLE consents (
    customer_id bigint NOT NULL REFERENCES customers,
    channel     text NOT NULL CHECK (channel IN ('sms', 'email')),
    status      text NOT NULL CHECK (status IN ('granted', 'refused')),
    changed_at  timestamptz NOT NULL,
    PRIMARY KEY (customer_id, channel)
);

CREATE TABLE customer_events (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id bigint NOT NULL REFERENCES customers,
    kind        text NOT NULL CHECK (kind IN ('cart_add', 'purchase')),
    occurred_at timestamptz NOT NULL
);
CREATE INDEX customer_events_by_kind ON customer_events (kind, occurred_at, customer_id);

CREATE TABLE campaigns (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    brief            text NOT NULL,
    status           text NOT NULL DEFAULT 'understanding' CHECK (status IN
                     ('understanding', 'asking', 'writing', 'ready', 'sending', 'done', 'failed')),
    -- Grows when the brief or a text is edited. An approval names the version it saw.
    version          integer NOT NULL DEFAULT 1,
    -- Only a plan that passed validation is written here.
    plan             jsonb,
    -- The model that answered the plan call.
    written_by       text NOT NULL DEFAULT '',
    error            text NOT NULL DEFAULT '',
    -- Until this moment one server is preparing the campaign. After it, another may take over.
    locked_until     timestamptz,
    approved_at      timestamptz,
    approved_version integer,
    created_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE texts (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    campaign_id bigint NOT NULL REFERENCES campaigns,
    channel     text NOT NULL CHECK (channel IN ('sms', 'email')),
    language    text NOT NULL DEFAULT 'tr',
    variant     text NOT NULL DEFAULT 'A',
    subject     text NOT NULL DEFAULT '',
    body        text NOT NULL DEFAULT '',
    status      text NOT NULL DEFAULT 'writing' CHECK (status IN ('writing', 'ready')),
    written_by  text NOT NULL DEFAULT '',
    UNIQUE (campaign_id, channel, language, variant)
);

-- The queue. One row is one message to one person on one channel.
CREATE TABLE messages (
    -- Never changes, and is the idempotency key sent to the provider.
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    campaign_id      bigint NOT NULL REFERENCES campaigns,
    campaign_version integer NOT NULL,
    customer_id      bigint NOT NULL REFERENCES customers,
    channel          text NOT NULL CHECK (channel IN ('sms', 'email')),
    -- What was approved: which text, and the name and address as they were then.
    text_id          bigint NOT NULL REFERENCES texts,
    first_name       text,
    address          text NOT NULL,
    status           text NOT NULL DEFAULT 'queued' CHECK (status IN
                     ('queued', 'retrying', 'unknown', 'sent', 'failed', 'consent_withdrawn')),
    -- The worker that holds the message, and until when. Only it writes the result.
    locked_by        uuid,
    locked_until     timestamptz,
    error            text NOT NULL DEFAULT '',
    sent_at          timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    -- The database itself refuses a second message to the same person.
    UNIQUE (campaign_id, customer_id, channel)
);
CREATE INDEX messages_queued ON messages (created_at) WHERE status = 'queued';
