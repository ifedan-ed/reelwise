-- 0039: lists hidden from a profile.
--
-- A grown-up picks, for any profile of the account (a kid's or a grown-up's,
-- their own included), lists whose titles that profile must never meet: any
-- title in one of them is left out of every card, page and search on that
-- profile and cannot be opened or played, even when it is also in a list
-- that is not hidden. A kid's age limit still holds on top: a title is
-- hidden when either says so (internal/userstate, internal/profiles.Guard).
--
-- Why an array on users and not a table of (profile, list) pairs: the users
-- row is read with every request already (the sign-in's one query embeds
-- it, internal/sessions and internal/devices), so knowing whether a profile
-- hides anything costs nothing, and the many profiles that hide nothing pay
-- nothing at all: no extra query on any page. For a profile that does hide
-- lists, a page's titles are matched in one more query, by list_items'
-- indexes (HiddenAmong, db/queries/rw_state.sql).
--
-- An array has no foreign key, so a deleted list is taken out of every
-- profile's array by the trigger below (a list goes with its owner too: the
-- cascade fires it as well). Without it the array would keep ids that point
-- at nothing; harmless to the queries, but the setting would no longer say
-- what it does.
ALTER TABLE users ADD COLUMN hidden_lists integer[] NOT NULL DEFAULT '{}';

CREATE FUNCTION users_forget_deleted_lists() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    -- users is small (an install's accounts and profiles), and only the
    -- rows that name a deleted list are written.
    UPDATE users u
    SET hidden_lists = ARRAY(SELECT x FROM unnest(u.hidden_lists) x
                             WHERE x NOT IN (SELECT id FROM gone))
    WHERE u.hidden_lists && ARRAY(SELECT id FROM gone);
    RETURN NULL;
END
$$;

CREATE TRIGGER lists_forget_hidden AFTER DELETE ON lists
    REFERENCING OLD TABLE AS gone FOR EACH STATEMENT EXECUTE FUNCTION users_forget_deleted_lists();
