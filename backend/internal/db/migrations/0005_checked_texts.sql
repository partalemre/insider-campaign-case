-- A text can be changed by the marketer, and a finding of the check that is
-- not a hard one can be accepted for the text it was found in.
ALTER TABLE texts
    ADD COLUMN edited boolean NOT NULL DEFAULT false,
    ADD COLUMN accepted jsonb NOT NULL DEFAULT '[]';
