-- Which job prepares a campaign. The hold (locked_until) says until when,
-- not whose it is: a job whose hold had run out and passed to another one
-- could not tell, and put the campaign back while the other was writing it.
-- Every take writes a new value here, and a job writes only where it still
-- finds its own.
ALTER TABLE campaigns ADD COLUMN locked_by uuid;
