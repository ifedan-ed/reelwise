-- Plays in Movie Night's own players (package playback).

-- name: PlaySessionGet :one
SELECT * FROM play_sessions WHERE id = $1 AND user_id = $2;

-- PlaySessionCloseOpen: starting a film closes the ones before it; a
-- person plays one thing at a time.
-- name: PlaySessionCloseOpen :exec
UPDATE play_sessions SET finished_at = now(), outcome = 'not_finished'
WHERE user_id = $1 AND finished_at IS NULL;

-- name: PlaySessionCreate :one
INSERT INTO play_sessions (id, user_id, media_type, tmdb_id, season, episode, title, jellyfin_item_id, started_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
RETURNING *;

-- PlaySessionFinish closes a play once: of two stops at once (a double
-- tap, two tabs) only one gets the row back, so a watch is recorded once.
-- A play closed before its end (another film was started meanwhile) can
-- still be finished as watched.
-- name: PlaySessionFinish :one
UPDATE play_sessions SET finished_at = @finished_at, outcome = @outcome
WHERE id = @id AND user_id = @user_id
  AND (finished_at IS NULL OR (outcome = 'not_finished' AND @outcome = 'watched'))
RETURNING *;

-- PlaySessionReopen: a closed play goes on (its stream was replaced, or the
-- film plays again after its end), so its end counts again.
-- name: PlaySessionReopen :exec
UPDATE play_sessions SET finished_at = NULL, outcome = NULL
WHERE id = $1 AND user_id = $2 AND finished_at IS NOT NULL;

-- PlayWatchedEpisodes: every regular episode of a show the person has
-- ticked (season 0, the specials, never decides what comes next).
-- name: PlayWatchedEpisodes :many
SELECT DISTINCT season::int AS season, episode::int AS episode FROM history
WHERE user_id = $1 AND media_type = 'episode' AND tmdb_id = $2 AND season >= 1 AND episode IS NOT NULL;

