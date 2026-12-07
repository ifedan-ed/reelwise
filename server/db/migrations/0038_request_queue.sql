-- 0038: a request is kept first and handed to Radarr or Sonarr after
-- (internal/arrqueue).
--
-- A request used to be sent to Radarr or Sonarr while the person waited,
-- and kept only once they had taken it. When Radarr was slow (its disks
-- saturated by a download burst, 13 to 19 s a call), the TV app gave up
-- first and nothing was requested, however often Request was pressed. Now
-- the row is written at once, the person is answered "Requested", and the
-- API, then the worker's job, hand it over, trying again with a growing
-- wait until Radarr or Sonarr takes it or clearly refuses it.
--
--   pending      not handed over yet. Such a row is a request like any
--                other for every reader (status 'requested'): the title
--                page reads "Requested" from it.
--   attempts     how many times handing it over was tried.
--   next_try_at  when it is tried next (pushed ahead while one try is
--                under way, so a try that died is taken up again later).
--   error        why it failed: Radarr's or Sonarr's refusal for a row
--                now 'failed', or the last failed try's reason for one
--                still pending.
--
-- One pending row per profile and title: pressing Request again (or for
-- more seasons) before it went merges into it. All additive: an older
-- API or worker ignores them (and sees pending rows as plain requests).
ALTER TABLE requests
    ADD COLUMN pending boolean NOT NULL DEFAULT false,
    ADD COLUMN attempts integer NOT NULL DEFAULT 0,
    ADD COLUMN next_try_at timestamp with time zone,
    ADD COLUMN error text;

CREATE UNIQUE INDEX requests_pending_one ON requests (user_id, media_type, tmdb_id) WHERE pending;
CREATE INDEX ix_requests_pending_due ON requests (next_try_at) WHERE pending;
