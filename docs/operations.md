# Backups and upgrades

## Upgrading

Take a backup first (below), then, with the ready-made image:

```sh
cd movienight
docker compose pull                # the version MOVIENIGHT_VERSION names
docker compose up -d --remove-orphans
docker compose ps                  # migrate exited 0, api healthy
docker compose logs --tail=50 api worker
```

With `MOVIENIGHT_VERSION=latest` each pull takes the newest build; a release number stays on that release until you change it. Built from source instead, replace the first two commands with `git pull` and `docker compose up -d --build --remove-orphans`.

When you fetch a newer `docker-compose.yml` as well, compare `.env` with the newest `compose/.env.example` first: a compose file that needs a new setting stops with a message naming it. Compose files from December 2026 on need `VALKEY_PASSWORD` (`openssl rand -hex 32`); add it to `.env`, and the next `docker compose up -d` restarts Valkey with the password and the services with it.

Browsers load the website's files with `Cache-Control: no-cache`, so an upgrade shows at the next page load.

`migrate` runs before `api` and `worker` on every start and applies any new database migrations. `api` and `worker` refuse to start on a schema they weren't built for, so a failed migration stops the upgrade instead of running new code on an old database.

Rolling back: migrations go forward only. To go back to an older version after an upgrade that added migrations (new files in `server/db/migrations/`), restore the backup you took before it, then set the older `MOVIENIGHT_VERSION` and run `docker compose up -d` (built from source: check out the older commit and `docker compose up -d --build`). Without new migrations, going back to the older version is enough.

## Upgrading from the Python version

Earlier versions of Reelwise, then called Movie Night, were a Python app (one `web` container). The Go server reads the same database, the same `.env` names and the same volumes, and takes over the database in place: `migrate` recognises the schema the Python version left (Alembic revision 0016, which every public release reached), records it, and only adds to it (tables for sessions, job runs and each person's sent digests, a time zone per person, reported or picked in Profile, and indexes).

1. Back up the database:

    ```sh
    docker compose exec -T postgres pg_dump -U movienight -Fc movienight > movienight-before-go.dump
    ```

2. Stop the Python app, so its background jobs don't run beside the new worker: `docker compose stop web`.

3. Update the code: `git pull`.

4. Check `.env`. The Go server has no placeholder defaults, so settings the Python version filled in by itself must now be in `.env`: `TIMEZONE` (the Python used `America/New_York`), `PUBLIC_URL`, `OWNER_USERNAME`, `MEILI_BASE_URL` (`http://meilisearch:7700`), the four `JELLYFIN_*` settings, and `LITELLM_BASE_URL` if you use AI (`http://litellm:4000/v1`). Add the one new setting, `TRUSTED_PROXY` (see [Self-hosting](self-hosting.md#3-put-it-behind-your-reverse-proxy)). `DATABASE_URL` and `VALKEY_URL` are set in the Compose file.

5. Start the new stack and remove the old `web` container:

    ```sh
    docker compose up -d --build --remove-orphans
    docker compose ps                  # migrate exited 0, api healthy, worker running
    ```

The Compose file now names its project `movienight`, so the volumes are `movienight_movienight-pg` and so on. If your checkout's folder has another name, your existing volumes carry that name instead: add `COMPOSE_PROJECT_NAME=<your folder name>` to `.env` before step 5, or the new stack would start with an empty database. `docker volume ls` shows which you have.

What people notice:

- Browsers sign in once more: the Python version kept sessions in signed cookies, the Go server keeps them on the server, so signing out really ends the session. Phones, Kodi and other players keep working: their tokens carry over, and so do Jellyfin links (same `SECRET_KEY`).
- Each person's dates follow their own time zone, reported by their browser at the next page load or by an app: history's days, "this year", Home's morning and evening rows, and the weeks and months of their digest emails. The Python version used one zone for everyone. History now merges watches per title and per day in that zone, so a rewatch on either side of local midnight shows as two entries.
- Times in the API carry the person's offset (`+01:00`) instead of UTC: the same instant.
- Votes round halves up (7.55 shows as 7.6), and "In your library, not watched yet" has a different daily shuffle.
- A few routes no client used were dropped: `GET /auth/config`, `GET /auth/oidc/config`, `POST /auth/oidc/logout`, `GET /me/digests`, `GET /ratings`, `POST /history/remove`, and the `POST` form of an episode's rating (`PUT` stays). The website, the phone app, Kodi and the Jellyfin plugin use none of them.


## Backups

Everything people did is in the `movienight-pg` Docker volume (Postgres). The Meilisearch and Valkey data need no backup: the library sync and the weekly catalog fill Meilisearch again, and Valkey holds only caches and short queues. Leave the `movienight-images` volume out of your backups too: it holds TMDB's pictures (up to `IMAGE_STORE_MAX_GB`, 50 GB by default), and Reelwise fetches any that are missing again.

Take a copy any time, and from cron every night:

```sh
docker compose exec -T postgres pg_dump -U movienight -Fc movienight > movienight-$(date +%F).dump
```

Restore one:

```sh
docker compose stop api worker
docker compose exec -T postgres pg_restore -U movienight -d movienight --clean --if-exists < movienight-YYYY-MM-DD.dump
docker compose up -d
```

Keep your `.env` too: `SECRET_KEY` decrypts the stored Jellyfin tokens.

## Logs

`docker compose logs api` and `docker compose logs worker` show one JSON line per event. Each request has an id (sent back as the `X-Request-ID` header, and `rid` on every line it wrote), so `grep <id>` finds one request's lines. The logs carry no search text, titles, names, usernames or email addresses: people appear by numeric id, query strings are cut, and email addresses are replaced. Logs rotate by size (`LOG_MAX_SIZE`, `LOG_MAX_FILES`; 5 × 10 MB per container by default).

### Sending logs and timelines to a monitoring tool

Reelwise can send what it logs to any tool that takes OpenTelemetry
(OTLP), such as Grafana Alloy, the OpenTelemetry Collector, Jaeger or
SigNoz. In `.env`:

```sh
OTEL_EXPORTER_OTLP_ENDPOINT=http://collector:4318
```

Then run `docker compose up -d`. The address must be one the containers
can reach: put your collector on Reelwise's Docker network, or use the
address of the machine it runs on. A media service on another machine
takes the same line in its own `.env`.

| What | What it holds |
|---|---|
| Timelines (traces) | Each request and each background job, with its database queries and its calls to the media service, Jellyfin, TMDB, Radarr and the other services |
| Logs | The lines of the log, each with its timeline's id (`trace_id`, also in the printed line) |
| Errors | Log records with `exception.type`, `exception.message` and `exception.stacktrace` |
| Numbers (metrics) | `http.server.request.duration`: how many requests each route had and how long they took. A film counts until its last byte is sent |

They appear as `reelwise-api`, `reelwise-worker` and `reelwise-media`.

What is sent holds less than the log on the server: no names or numeric
ids of people, no titles, searches, file names, folders, addresses or
stream links. An error is sent as its kind, such as `Radarr: HTTP 400`,
`Postgres error 23505` or `no such file or directory`. Its full text is in
the log on the server: search there for the same `trace_id`. Health checks
have no timeline.

Nothing waits for your collector. When it is slow or down, Reelwise drops
what it can't hold and writes a warning at most every five minutes.

To send timelines only, for example straight to Jaeger or Tempo, add
`OTEL_LOGS_EXPORTER=none` and `OTEL_METRICS_EXPORTER=none`. The other
settings are in [configuration](configuration.md#opentelemetry).

## Admin commands

| Command | What it does |
|---|---|
| `docker compose exec api admin user list` | Lists accounts, and each account's profiles under it (`profile of NAME`, `kid`) |
| `docker compose exec api admin user add NAME` | Makes an account with a password (`--name`, `--email`, `--stdin`) |
| `docker compose exec api admin user password NAME` | Sets or resets a password, and signs that person's browsers out |
| `docker compose exec api admin user nopassword NAME` | Removes a password (OIDC sign-in only) |
| `docker compose exec api admin devices signout NAME` | Signs out every phone and TV of one person |
| `docker compose exec api admin arr check` | Lists Radarr's and Sonarr's root folders and quality profiles, and checks the settings name real ones ([Requests](requests.md)) |
| `docker compose exec -T api admin import seerr-requests -url URL < key` | Copies Seerr's request history once, Seerr's API key on standard input (`-map`, `-dry`; see [Requests](requests.md#coming-from-seerr)) |
| `docker compose run --rm worker -run catalog` | Runs scheduled jobs once now, by name, in order, and exits. The names: `media-scan`, `requests`, `arr-imports`, `plays`, `library`, `imdb`, `mdblist`, `titles`, `up-next`, `up-next-changes`, `catalog`, `digest-week`, `digest-month`, `digest-year`, `digest-catch-up`, `image-fill`, `push` and `cleanup` (a job whose feature is off isn't there; [Limits and schedules](limits.md#background-jobs) says what each does) |
| `docker compose exec api admin updates list` | Lists the phone app updates published from this server and the runtimes phones ask about; `publish`, `rollback`, `prune -keep N` and `delete -id ID` manage them ([Apps](devices.md#over-the-air-updates-from-your-own-server)) |
| `docker compose exec postgres psql -U movienight -c "SELECT max(version) FROM schema_migrations"` | Shows which migration the database is at |

Admins are `OWNER_USERNAME` and the names in `ADMIN_USERS`. On the website they also get Profile → Rescan Jellyfin library and Sync MDBList lists now, and can remove a curated or MDBList list for everyone. The top of their Profile says when something Reelwise does by itself went wrong, such as an unfinished library sync or MDBList refusing requests.

## More than one server process

`api` keeps nothing of its own: sessions are in Postgres, caches and limits in Valkey, and TMDB's pictures in the `movienight-images` volume, which every `api` and `worker` mounts. You can run several (`docker compose up -d --scale api=2` behind a proxy that balances between them; the fixed port in the Compose file then needs changing). Several `worker`s share the work too: one holds the schedule at a time (another takes over within seconds if it stops), each scheduled run is claimed in the database so none runs twice, and the queues are shared.

## Deleting someone

There is no self-service delete button. To delete a person:

1. Take a backup (above).
2. Sign out their phones and TVs:
   `docker compose exec api admin devices signout <username>`.
3. Remove them from your sign-in provider, or from what grants them
   Reelwise there, so they can't sign in and get a fresh account.
4. Delete their data. Every per-person table cascades from `users`, and
   so do the account's profiles with all of theirs:

   ```sh
   docker compose exec -T postgres psql -U movienight -d movienight -c "DELETE FROM users WHERE username = 'alice'"
   ```

   If `USER_ALIASES` names them, take that out too.
5. Outside Reelwise, as needed: their Jellyfin account. Their requests
   are Reelwise's rows and go with step 4; what Radarr and Sonarr
   downloaded stays for the household.

Their data remains in your backups until those expire. The logs only
ever had their numeric id.

## What other services learn

- The AI model gets titles, ratings and comments for "Picked for you" and
  the digests' wording, and the words of a search for the best guess. It
  never gets names or email addresses.
- TMDB gets searches and title ids, and the server's own picture
  requests; people's browsers and phones don't contact TMDB.
- MDBList gets list links, searches and title ids. Radarr and Sonarr get
  the title of each request (its TMDB or TheTVDB id), never who asked.
- The subtitle sites get a title's IMDb or TMDB id, its name and year,
  the episode and the language; OpenSubtitles also gets the file's hash.
  None of them learns who searched.
- Error reports, when they are set up, carry the error, its stack trace,
  the browser or OS, the app version and the page's path without its
  query; no names, emails, tokens or request bodies. The website and the
  app send them through Reelwise, so the collector never sees a visitor's
  IP address.
- An OpenTelemetry receiver, when one is set up, gets the log's lines and
  the timelines without names, ids, titles, searches, files or addresses
  ([Sending logs](#sending-logs-and-timelines-to-a-monitoring-tool)).
- People download their data in Profile → Download my data
  (`/api/v1/export`, one JSON file).

## Troubleshooting

The api writes request lines and the best-guess log. The worker writes the
syncs, the AI rows and the digests. Read them with
`docker compose logs api` or `... logs worker`.

- No "Best guess" in search. The website and the phone only ask for one
  when a search has 4 or more words and matched no title closely. Check
  `SEARCH_AI_MODEL` and `LITELLM_API_KEY`, then grep the api log for
  `search AI`.
- "MDBList refused Reelwise's requests". MDBList's own limit for the key
  was reached. The background scores fill keeps to its share
  (`SCORES_FILL_SHARE`), so something else spent the rest: another app on
  the same key, or many lists. Kept scores and lists go on showing, and it
  asks again when MDBList says its count starts again (midnight UTC). If
  it happens every day, lower `SCORES_FILL_SHARE` or get a bigger MDBList
  plan.
- Profile says the library sync didn't finish. Jellyfin's answer was
  incomplete or listed nothing, so nothing was removed. Check
  `JELLYFIN_USER_ID` and that user's library access, then press Rescan
  Jellyfin library. The worker log has a `library sync` line.
- Home says "Picked for you couldn't be made just now". The AI didn't
  answer, or none of its picks were found on TMDB. Reelwise waits 10
  minutes, then twice as long after each failure, up to 6 hours. Check the
  `LITELLM_*` settings and grep the worker log for `AI rows`.
- Plays don't show up. The person must connect Jellyfin in Profile →
  Jellyfin. "Get my Jellyfin plays now" on that page syncs at once. A failed
  read shows at the top of Profile and as a `plays sync` line in the worker
  log. Plays that Jellyfin lists without a date are not added, and the
  person is told how many.
- The webhook or the plugin gets 503. `JELLYFIN_WEBHOOK_SECRET` is empty.
- Kodi asks to connect again. Its token ran out after 90 days unused or a
  year in all, or it was signed out. The TV says which. Open the add-on and
  type its new code in Profile → Kodi and other players.
- `docker compose up` says network `movienight-ai` not found. Run
  `docker network create movienight-ai`, or start the LiteLLM stack first.
- A setting seems ignored. Unknown names in `.env` are ignored silently.
  Compare the spelling with [configuration](configuration.md).
- The phone app's sign-in and update problems are in
  [mobile/README.md](https://github.com/ifedan-ed/reelwise/blob/main/mobile/README.md).
