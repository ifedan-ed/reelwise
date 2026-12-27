// The copies saved on this phone, for the screens and the player: the list
// (asked of the native side while something is downloading), saving,
// removing, and the place in each. The rules are in ./logic.
import { useEffect, useSyncExternalStore } from "react";
import { AppState, Platform } from "react-native";
import AsyncStorage from "@react-native-async-storage/async-storage";

import { saves } from "../../../modules/saves";
import { api, ApiError, authHeaders, serverUrl, titlePath } from "../api";
import { isOnline, onOnlineChange } from "../net";
import { send } from "../outbox";
import { absolute } from "../player/watchApi";
import { CAPS } from "../player/logic";
import { img } from "../theme";
import { isTV } from "../tv";
import type { PlaceOut, SaveOut, WatchOut } from "../types";
import {
  bytes, creditsOf, endingOf, extrasOf, localWatch, missing, ownerPrefix, parseSaved, placeToStart, saveId,
  type Saved, type SavedPlace, type SaveMeta, type SaveTarget,
} from "./logic";

/** Phones with the app's own player (libmpv needs Android 8). */
export const canSave = !!saves && Platform.OS === "android" && Number(Platform.Version) >= 26 && !isTV;

const OWNER = "mn:saves:owner";
let owner = "";
let list: Saved[] = [];
let raw = "";
const listeners = new Set<() => void>();
let timer: ReturnType<typeof setTimeout> | null = null;

function show(next: Saved[], key: string) {
  if (key === raw) return;
  raw = key;
  list = next;
  listeners.forEach((l) => l());
}

/** Whose copies show: the profile in use. Kept on the phone, so they are
 * there without a connection too. */
export function setOwner(profileId: number) {
  const next = ownerPrefix(serverUrl(), profileId);
  if (!canSave || next === owner) return;
  owner = next;
  AsyncStorage.setItem(OWNER, next).catch(() => {});
  refresh();
}

/** Signed in, before the server has said who is watching (or offline). */
export async function loadOwner() {
  if (!canSave || owner) return;
  const kept = await AsyncStorage.getItem(OWNER).catch(() => null);
  if (kept && !owner) { owner = kept; await refresh(); }
}

export async function refresh(): Promise<void> {
  if (!saves || !owner) return;
  const mine = owner;
  const files = await saves.list().catch(() => null);
  if (!files || mine !== owner) return;
  const next = parseSaved(files, mine);
  show(next, JSON.stringify(next));
  renewExpired();
  if (timer) clearTimeout(timer);
  timer = null;
  // Only while something moves and the app is open: Android's download
  // manager does the work without us.
  if (AppState.currentState === "active" && next.some((s) => s.state === "running" || s.state === "queued")) timer = setTimeout(refresh, 2000);
}
AppState.addEventListener("change", (s) => { if (s === "active") refresh(); });
onOnlineChange(() => { if (isOnline()) refresh(); });

export function useSaves(): Saved[] {
  return useSyncExternalStore((fn) => { listeners.add(fn); return () => listeners.delete(fn); }, () => list);
}

export function useSaved(t: SaveTarget): Saved | undefined {
  const id = saveId(owner, t);
  return useSaves().find((s) => s.id === id);
}

export const savedCopy = (t: SaveTarget) => list.find((s) => s.id === saveId(owner, t) && s.state === "done");

// ------------------------------------------------------------------ saving

/** Asks the server for a copy: its size and the smaller ones offered come
 * with it. Nothing is downloaded before begin(). */
export const askSave = (t: SaveTarget, quality: string | null = null, replace: string | null = null) =>
  api.post<SaveOut>(`${titlePath({ media_type: t.media, tmdb_id: t.tmdbId })}/save`, {
    season: t.season, episode: t.episode, caps: CAPS, ...(quality ? { quality } : {}), ...(replace ? { replace } : {}),
  });

/** The sign-in goes to the server only, for a proxy that guards it; a media
 * service of its own opens to the ticket in the address. */
const headersFor = (url: string) => (absolute(url).startsWith(`${serverUrl()}/`) ? authHeaders() : {});

const from = (s: SaveOut) => absolute(s.parts > 0 ? s.part_url : s.watch.url);

export async function begin(t: SaveTarget, first: SaveOut, quality: string | null, name: string, poster: string | null) {
  if (!saves) return;
  const s = quality ? await askSave(t, quality, first.watch.ticket) : first;
  const free = await saves.free();
  // Half a gigabyte is left for the phone itself.
  if (free < s.size_bytes + 5e8) throw new Error(`Not enough room: this needs ${bytes(s.size_bytes)}, and the phone has ${bytes(free)} free`);
  const id = saveId(owner, t);
  const extras = extrasOf(s);
  const meta: SaveMeta = { ...t, title: s.watch.title, name, quality, size: s.size_bytes, extras, poster, watch: s.watch };
  await saves.start(id, s.watch.title, from(s), s.parts, endingOf(s), headersFor(from(s)), JSON.stringify(meta));
  mended.add(id);
  await refresh();
  fetchExtras(id, meta, missing({ meta, names: [] }));
}

/** The subtitles and the poster. One that doesn't come in doesn't hold the
 * film up: it is asked for once more each time the app starts (mend). */
async function fetchExtras(id: string, meta: SaveMeta, names: string[]) {
  for (const n of names) {
    const path = n === "poster.jpg" ? img(meta.poster) : meta.extras[n];
    if (path) await saves!.fetch(id, n, absolute(path), headersFor(path)).catch(() => {});
  }
  refresh();
}

const mended = new Set<string>();
async function mend(s: Saved) {
  mended.add(s.id);
  // The old addresses have run out by now.
  const fresh = await askSave(s.meta, s.meta.quality, s.meta.watch.ticket).catch(() => null);
  if (!fresh) return;
  const meta = { ...s.meta, watch: fresh.watch, extras: extrasOf(fresh) };
  await saves!.write(s.id, "meta.json", JSON.stringify(meta));
  await fetchExtras(s.id, meta, missing({ meta, names: s.names }));
}

// A copy whose address ran out (six hours) goes on with a new one, as soon
// as the app is open and online.
const renewing = new Set<string>();
function renewExpired() {
  if (!isOnline()) return;
  for (const s of list) {
    if (s.state === "expired") renew(s);
    else if (s.state === "done" && missing(s).length && !mended.has(s.id)) mend(s);
  }
}

async function renew(s: Saved): Promise<string | null> {
  if (renewing.has(s.id)) return null;
  renewing.add(s.id);
  mended.add(s.id);
  try {
    const next = await askSave(s.meta, s.meta.quality, s.meta.watch.ticket);
    // Parts of two different files make no film.
    if (next.parts !== s.parts || (s.next > 0 && next.watch.duration_s !== s.meta.watch.duration_s)) throw new ApiError(410, "This film's file has changed. Save it again.");
    const meta = { ...s.meta, watch: next.watch, extras: extrasOf(next) };
    await saves!.write(s.id, "meta.json", JSON.stringify(meta));
    await saves!.resume(s.id, from(next), headersFor(from(next)));
    await refresh();
    fetchExtras(s.id, meta, missing({ meta, names: s.names }));
    return null;
  } catch (e) {
    // Refused for good, not for now: said on the copy, and not asked again.
    if (e instanceof ApiError && [404, 410, 422].includes(e.status)) { await saves!.fail(s.id, "gone").catch(() => {}); refresh(); }
    return (e as Error).message;
  } finally {
    renewing.delete(s.id);
  }
}

/** Try again after a failure. Answers why it can't, if so. */
export const again = (s: Saved) => renew(s);

export async function remove(s: Saved) {
  await saves?.remove(s.id);
  await refresh();
}

/** Signing out on purpose: nothing of the person's stays. */
export async function removeAll() {
  if (!saves) return;
  for (const f of await saves.list().catch(() => [])) await saves.remove(f.id).catch(() => {});
  owner = "";
  show([], "");
  await AsyncStorage.removeItem(OWNER).catch(() => {});
}

/** The server ended the sign-in: the copies stay, unseen, for the same
 * profile's next sign-in here. */
export function forgetOwner() {
  owner = "";
  show([], "");
  AsyncStorage.removeItem(OWNER).catch(() => {});
}

/** How many copies there are of anybody on this phone (asked at sign-out). */
export const countAll = async () => (saves ? (await saves.list().catch(() => [])).length : 0);

// ------------------------------------------------------------------ playing

/** A saved copy as a play, starting where the person got to last, on this
 * phone or (online) on any other device. null: not saved. */
export async function openSaved(t: SaveTarget): Promise<{ id: string; watch: WatchOut; place: SavedPlace | null } | null> {
  if (!canSave) return null;
  if (!owner) await loadOwner();
  await refresh();
  const s = savedCopy(t);
  if (!s) return null;
  const qs = t.season != null && t.episode != null ? `?season=${t.season}&episode=${t.episode}` : "";
  const server = isOnline()
    ? await api.get<PlaceOut>(`${titlePath({ media_type: t.media, tmdb_id: t.tmdbId })}/saved-play${qs}`, 4000).catch(() => null) : null;
  const watch = localWatch(s);
  // Without a connection only a saved episode can follow.
  const n = watch.next;
  const next = n && (isOnline() || savedCopy({ ...t, season: n.season, episode: n.episode })) ? n : undefined;
  return { id: s.id, watch: { ...watch, next, resume_s: placeToStart(s.place, server) }, place: s.place };
}

/** Kept with the copy while it plays, so nothing is lost when the app ends. */
export const keepPlace = (id: string, p: SavedPlace) => { saves?.write(id, "place.json", JSON.stringify(p)).catch(() => {}); };

/** Stopped: the server hears where, at once or when the phone is online. */
export function reportSaved(t: SaveTarget, w: WatchOut, viewing: string, position: number, duration: number) {
  send("POST", `${titlePath({ media_type: t.media, tmdb_id: t.tmdbId })}/saved-play`, {
    id: viewing, season: t.season, episode: t.episode, position_s: Math.max(0, position), duration_s: duration || w.duration_s,
    credits_s: creditsOf(w), at: new Date().toISOString(),
  }, { key: `saved:${viewing}` });
}

/** The list kept fresh while a screen shows it. */
export function useFreshSaves() {
  useEffect(() => { refresh(); }, []);
  return useSaves();
}
