-- A text that the check refused stays as it was written while the model
-- corrects it, and says so (checking). What the first text was refused for
-- is kept with the corrected one (corrected), so that the screen can say
-- what changed and why, also after it is opened again.
ALTER TABLE texts
    ADD COLUMN checking boolean NOT NULL DEFAULT false,
    ADD COLUMN corrected jsonb NOT NULL DEFAULT '[]';
