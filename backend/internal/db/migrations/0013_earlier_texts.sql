-- The texts that stood in the place of this one before the model changed it
-- at the marketer's wish, the oldest first: "Eskiye dön" takes the last one
-- back, with everything that was known about it.
ALTER TABLE texts ADD COLUMN earlier jsonb NOT NULL DEFAULT '[]';
