-- Requests (migration 0028): Movie Night's own history of who asked for
-- what. The Radarr/Sonarr side of a request (has it, downloading) is not
-- kept here but read from them (internal/arr).

-- RequestsPage is one page of requests, newest first: everyone's, or one
-- profile's (@mine). requested_by is the asking profile's name.
-- name: RequestsPage :many
SELECT r.id, r.media_type, r.tmdb_id, r.seasons, r.episodes, r.done_at, r.status, r.created_at,
       coalesce(u.display_name, u.username)::text AS requested_by
FROM requests r
JOIN users u ON u.id = r.user_id
WHERE NOT @mine::boolean OR r.user_id = @user_id::integer
ORDER BY r.created_at DESC, r.id DESC
LIMIT @lim::integer OFFSET @off::integer;

-- name: RequestsCount :one
SELECT count(*)::integer FROM requests
WHERE NOT @mine::boolean OR user_id = @user_id::integer;

-- OpenEpisodeRequests is every episode request (migration 0034) not yet
-- playable in full, made in the last 60 days, for the arr-imports job to
-- check after an import's scan and sync. Older ones are left: an episode
-- that turns up after two months is no longer what the request was for.
-- name: OpenEpisodeRequests :many
SELECT id, tmdb_id, episodes FROM requests
WHERE done_at IS NULL AND episodes <> '[]'::jsonb AND status = 'requested' AND NOT pending
  AND media_type = 'tv' AND created_at > now() - interval '60 days'
ORDER BY created_at
LIMIT 500;

-- name: MarkRequestsDone :exec
UPDATE requests SET done_at = now() WHERE id = ANY(@ids::integer[]) AND done_at IS NULL;

-- ---- The one-time import of Seerr's history (internal/seerrimport) ----

-- name: SeerrUserMap :many
SELECT seerr_user_id, user_id FROM seerr_user_map;

-- ImportSeerrRequest adds one of Seerr's requests. One Seerr made from here
-- already has its row (seerr_request_id): that row keeps its profile, and
-- takes Seerr's seasons, status and time. inserted is false then.
-- name: ImportSeerrRequest :one
INSERT INTO requests (user_id, media_type, tmdb_id, seasons, status, seerr_request_id, created_at)
VALUES (@user_id, @media_type, @tmdb_id, @seasons::integer[], @status, @seerr_request_id, @created_at)
ON CONFLICT (seerr_request_id) DO UPDATE
    SET seasons = EXCLUDED.seasons, status = EXCLUDED.status, created_at = EXCLUDED.created_at
RETURNING (xmax = 0)::boolean AS inserted;

-- ---- The request queue (migration 0038, internal/arrqueue) ----

-- QueueRequest keeps a request to hand to Radarr or Sonarr (pending, due
-- now). Pressing Request again for a title that the profile's pending
-- request is for merges into it (AddApproval's rule): the whole show when either
-- ask was the whole show (no seasons and no episodes), else the seasons
-- and the episodes of both; it keeps its date, its tries and when it is
-- tried next (a press does not hurry a Radarr that is down).
-- name: QueueRequest :one
INSERT INTO requests AS a (user_id, approved_by, media_type, tmdb_id, seasons, episodes, status, pending, next_try_at)
VALUES (@user_id, @approved_by, @media_type, @tmdb_id, @seasons::integer[], @episodes::jsonb, 'requested', true, now())
ON CONFLICT (user_id, media_type, tmdb_id) WHERE pending DO UPDATE SET
    approved_by = coalesce(a.approved_by, EXCLUDED.approved_by),
    seasons = CASE
        WHEN (cardinality(a.seasons) = 0 AND a.episodes = '[]'::jsonb)
          OR (cardinality(EXCLUDED.seasons) = 0 AND EXCLUDED.episodes = '[]'::jsonb) THEN '{}'::integer[]
        ELSE ARRAY(SELECT DISTINCT n FROM unnest(a.seasons || EXCLUDED.seasons) n ORDER BY n) END,
    episodes = CASE
        WHEN (cardinality(a.seasons) = 0 AND a.episodes = '[]'::jsonb)
          OR (cardinality(EXCLUDED.seasons) = 0 AND EXCLUDED.episodes = '[]'::jsonb) THEN '[]'::jsonb
        ELSE (SELECT coalesce(jsonb_agg(e ORDER BY (e->>0)::int, (e->>1)::int), '[]'::jsonb)
              FROM (SELECT DISTINCT e FROM jsonb_array_elements(a.episodes || EXCLUDED.episodes) e) u) END
RETURNING id;

-- ClaimRequest takes the pending request due first, if any, for one try:
-- counted, and pushed lease_s seconds ahead, so no other API replica or
-- worker takes it meanwhile, and a try that died (a restart) is taken up
-- again after. SKIP LOCKED: two claimers at once take two rows.
-- name: ClaimRequest :one
UPDATE requests r SET attempts = r.attempts + 1, next_try_at = now() + make_interval(secs => @lease_s::integer)
WHERE r.id = (SELECT q.id FROM requests q WHERE q.pending AND q.next_try_at <= now()
              ORDER BY q.next_try_at, q.id LIMIT 1 FOR UPDATE SKIP LOCKED)
RETURNING r.id, r.user_id, r.media_type, r.tmdb_id, r.seasons, r.episodes, r.attempts, r.created_at;

-- The ends of a try. Each names the ask it handed over (seasons and
-- episodes as claimed): a press merged into the row meanwhile changes it,
-- no row is touched, and the row is tried again soon for the new ask.

-- RequestDelivered: Radarr or Sonarr took it. episodes becomes the asked
-- episodes it did not want yet (nobody's new request otherwise).
-- name: RequestDelivered :execrows
UPDATE requests SET pending = false, next_try_at = NULL, error = NULL, episodes = @kept::jsonb
WHERE id = @id AND pending AND seasons = @seasons::integer[] AND episodes = @episodes::jsonb;

-- RequestDropped: they had everything asked for already, on the first
-- try: nobody's new request, so not kept (as a request answered "already"
-- never was).
-- name: RequestDropped :execrows
DELETE FROM requests
WHERE id = @id AND pending AND seasons = @seasons::integer[] AND episodes = @episodes::jsonb;

-- RequestRefused: they refused it for good; the title page shows why.
-- name: RequestRefused :execrows
UPDATE requests SET pending = false, next_try_at = NULL, status = 'failed', error = @error
WHERE id = @id AND pending AND seasons = @seasons::integer[] AND episodes = @episodes::jsonb;

-- RequestRetry: tried again at next_try_at (a failed try's wait, or now
-- for an ask that changed under a try).
-- name: RequestRetry :exec
UPDATE requests SET next_try_at = @next_try_at, error = sqlc.narg(error) WHERE id = @id AND pending;

-- PendingCount is how many requests wait to be handed over (the worker's
-- log, the tests).
-- name: PendingCount :one
SELECT count(*)::integer FROM requests WHERE pending;

-- TitleRequest is a title's latest request here (by anyone; not DRY_RUN's)
-- and whether one waits to be handed over: the title page's "requested
-- on", its "Requested" before Radarr or Sonarr has it, and why the latest
-- failed. No row when never asked for.
-- name: TitleRequest :one
SELECT r.created_at, r.status, r.error,
       EXISTS (SELECT 1 FROM requests p WHERE p.media_type = r.media_type AND p.tmdb_id = r.tmdb_id AND p.pending)::boolean AS pending
FROM requests r
WHERE r.media_type = @media_type AND r.tmdb_id = @tmdb_id AND r.status <> 'dry_run'
ORDER BY r.created_at DESC, r.id DESC LIMIT 1;

-- PendingAsks is what of a show the requests waiting to be handed over ask
-- for (the show and season pages read "Requested" from them).
-- name: PendingAsks :many
SELECT seasons, episodes FROM requests WHERE media_type = 'tv' AND tmdb_id = @tmdb_id AND pending;
