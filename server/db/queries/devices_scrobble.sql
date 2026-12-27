-- Scrobbles, the Jellyfin plugin's events and watch progress (package
-- scrobble).

-- ScrobbleAdd records a reported watch once per (person, source, ref): the
-- unique index decides, in the same statement, so two reports of one play
-- at once (Kodi retrying while the first is still being answered) cannot
-- both be recorded. No row back: recorded before.
-- name: ScrobbleAdd :one
INSERT INTO history (user_id, media_type, tmdb_id, season, episode, title, watched_at, source, source_ref)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (user_id, source, source_ref) DO NOTHING
RETURNING id;

-- name: ProgressSave :exec
INSERT INTO watch_progress (user_id, key, media_type, tmdb_id, season, episode, title, episode_title,
                            position_s, duration_s, state, client, device, jellyfin_item_id, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, now())
ON CONFLICT (user_id, key) DO UPDATE SET
    media_type = EXCLUDED.media_type, tmdb_id = EXCLUDED.tmdb_id, season = EXCLUDED.season,
    episode = EXCLUDED.episode, title = EXCLUDED.title, episode_title = EXCLUDED.episode_title,
    position_s = EXCLUDED.position_s, duration_s = EXCLUDED.duration_s, state = EXCLUDED.state,
    client = EXCLUDED.client, device = EXCLUDED.device, jellyfin_item_id = EXCLUDED.jellyfin_item_id,
    updated_at = EXCLUDED.updated_at;

-- name: ProgressClear :exec
DELETE FROM watch_progress WHERE user_id = $1 AND key = $2;

-- ProgressSaveOffline keeps a place reached in a saved copy without a
-- connection, dated when the person was there: never over a newer place,
-- and not at all when the title was watched to its end since.
-- name: ProgressSaveOffline :exec
INSERT INTO watch_progress (user_id, key, media_type, tmdb_id, season, episode, title, episode_title,
                            position_s, duration_s, state, client, device, jellyfin_item_id, updated_at)
SELECT @user_id::integer, @key::text, @media_type::text, @tmdb_id::integer, sqlc.narg(season)::integer, sqlc.narg(episode)::integer,
       @title::text, sqlc.narg(episode_title)::text, @position_s::integer, sqlc.narg(duration_s)::integer, 'stopped',
       @client::text, @device::text, NULL, @at::timestamptz
WHERE NOT EXISTS (SELECT 1 FROM history h WHERE h.user_id = @user_id::integer AND h.media_type = @media_type::text AND h.tmdb_id = @tmdb_id::integer
                  AND h.season IS NOT DISTINCT FROM sqlc.narg(season)::integer
                  AND h.episode IS NOT DISTINCT FROM sqlc.narg(episode)::integer AND h.watched_at > @at::timestamptz)
ON CONFLICT (user_id, key) DO UPDATE SET
    title = EXCLUDED.title, episode_title = EXCLUDED.episode_title, position_s = EXCLUDED.position_s,
    duration_s = EXCLUDED.duration_s, state = EXCLUDED.state, client = EXCLUDED.client, device = EXCLUDED.device,
    updated_at = EXCLUDED.updated_at
WHERE watch_progress.updated_at < EXCLUDED.updated_at;

-- ProgressClearBefore: a saved copy was watched to its end at that moment;
-- a place reached since (watching it again) stays.
-- name: ProgressClearBefore :exec
DELETE FROM watch_progress WHERE user_id = @user_id AND key = @key AND updated_at <= @at::timestamptz;

-- name: ProgressAt :one
SELECT position_s, updated_at FROM watch_progress WHERE user_id = @user_id AND key = @key;

-- WatchedLast: when the title was last watched to its end (no place then).
-- name: WatchedLast :one
SELECT watched_at FROM history WHERE user_id = @user_id AND media_type = @media_type AND tmdb_id = @tmdb_id
  AND season IS NOT DISTINCT FROM sqlc.narg(season)::integer AND episode IS NOT DISTINCT FROM sqlc.narg(episode)::integer
  AND watched_at IS NOT NULL
ORDER BY watched_at DESC LIMIT 1;
