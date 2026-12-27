// Saved copies ("Save offline"): the rules, without React or native code,
// so tests can load them (tests/saves.test.cjs).
import type { SavedFile } from "../../../modules/saves";
import type { SaveOut, WatchOut } from "../types";

export type SaveTarget = { media: string; tmdbId: number; season: number | null; episode: number | null };

/** What is kept beside a copy (meta.json): the server's answer, to play it
 * without the server, and what the Saved page shows. */
export type SaveMeta = SaveTarget & {
  title: string;
  /** The show's or film's own name, without the episode. */
  name: string;
  quality: string | null;
  size: number;
  /** The answer's addresses of the files beside the film, by local name. */
  extras: Record<string, string>;
  poster: string | null;
  watch: WatchOut;
};

/** Where the person got to in a copy, and the subtitle chosen (place.json). */
export type SavedPlace = { position: number; at: string; sub?: number | `o${number}` | null; delay?: number };

export type Saved = Omit<SavedFile, "meta" | "place"> & { meta: SaveMeta; place: SavedPlace | null };

const plain = (s: string) => s.replace(/^https?:\/\//i, "").replace(/[^A-Za-z0-9.-]/g, "_");

/** Whose copy: each profile sees its own, on the server it is from. */
export const ownerPrefix = (server: string, profileId: number) => `${plain(server)}_${profileId}_`;

export const saveId = (owner: string, t: SaveTarget) =>
  `${owner}${t.media}-${t.tmdbId}${t.season != null && t.episode != null ? `-${t.season}-${t.episode}` : ""}`;

/** The copies of one owner, as the native side lists them; one whose
 * description can't be read is left out (its Remove is a new save). */
export function parseSaved(files: SavedFile[], owner: string): Saved[] {
  const out: Saved[] = [];
  for (const f of files) {
    if (!f.id.startsWith(owner)) continue;
    try {
      out.push({ ...f, meta: JSON.parse(f.meta ?? ""), place: f.place ? JSON.parse(f.place) : null });
    } catch { /* cut off while it was made */ }
  }
  return out;
}

/** The file's ending: its own container, or MP4 for a converted copy. */
export const endingOf = (s: Pick<SaveOut, "parts" | "watch">) =>
  s.parts > 0 ? "mp4" : (/\.([a-z0-9]{2,5})(?:\?|$)/i.exec(s.watch.url)?.[1] ?? "mkv").toLowerCase();

/** What mpv opens: the file, or the parts read as the one MP4 they make. */
export const playUrl = (files: string[]) => (files.length === 1 ? files[0] : `lavf://concat:${files.join("|")}`);

/** The files worth having beside the film: subtitles mpv can't read out of
 * it (all of them for a converted copy, which has none inside). */
export function extrasOf(s: Pick<SaveOut, "parts" | "watch">): Record<string, string> {
  const out: Record<string, string> = {};
  for (const t of s.watch.subtitles) {
    if (t.url && (t.external || s.parts > 0)) out[`sub-${t.index}.${t.kind === "ass" ? "ass" : "vtt"}`] = t.url;
  }
  for (const o of s.watch.online_subtitles) out[`sub-o${o.id}.${o.kind === "ass" ? "ass" : "vtt"}`] = o.url;
  return out;
}

/** The files beside the film that haven't come in. */
export const missing = (s: Pick<Saved, "meta" | "names">) =>
  [...(s.meta.poster ? ["poster.jpg"] : []), ...Object.keys(s.meta.extras)].filter((n) => !s.names.includes(n));

/** The server's answer as the player takes it for the copy: local files,
 * and nothing that would need the server. */
export function localWatch(s: Pick<Saved, "meta" | "files" | "path" | "parts" | "names">): WatchOut {
  const w = s.meta.watch;
  const local = (url: string) => {
    const name = Object.keys(s.meta.extras).find((n) => s.meta.extras[n] === url);
    return name && s.names.includes(name) ? `${s.path}/${name}` : null;
  };
  const subtitles = w.subtitles.map((t) => ({ ...t, url: t.url ? local(t.url) : null }))
    // Inside the file, mpv reads them itself; else only those that are here.
    .filter((t) => t.url || (s.parts === 0 && !t.external));
  const online = w.online_subtitles.flatMap((o) => { const url = local(o.url); return url ? [{ ...o, url, can_remove: false }] : []; });
  return {
    ...w, url: playUrl(s.files), ticket: "saved", subtitles, online_subtitles: online, subtitle_search: false,
    // A converted copy has the one track it was made with.
    audio: s.parts > 0 ? w.audio.filter((a) => a.index === w.audio_index) : w.audio,
  };
}

/** Where to start: the newer of this phone's place and the server's. */
export function placeToStart(own: SavedPlace | null, server: { position_s: number; at?: string | null } | null): number {
  if (!server?.at) return own?.position ?? 0;
  if (!own || Date.parse(server.at) > Date.parse(own.at)) return server.position_s;
  return own.position;
}

/** The server's rule for "watched" (WatchedAtEnd in playback/browser.go). */
export function watchedAtEnd(position: number, duration: number, credits: number): boolean {
  if (position <= 0) return false;
  if (credits > 0 && (duration <= 0 || credits >= duration / 2) && position >= credits) return true;
  return duration > 0 && position >= duration * 0.9;
}

/** Where the end credits start, 0 when nothing says so. */
export const creditsOf = (w: Pick<WatchOut, "segments">) =>
  w.segments.filter((s) => s.kind === "credits").reduce((a, s) => (a === 0 || s.start_s < a ? Math.floor(s.start_s) : a), 0);

let viewings = 0;
/** One per viewing of a saved copy, so the server counts it once. */
export const newViewing = () => `${Date.now().toString(36)}-${(++viewings).toString(36)}-${Math.random().toString(36).slice(2, 10)}`;

export function bytes(n: number): string {
  if (n >= 1e9) return `${(n / 1e9).toFixed(n >= 1e10 ? 0 : 1)} GB`;
  return `${Math.max(1, Math.round(n / 1e6))} MB`;
}

/** 0 to 100. A converted copy's size is only guessed before it is made, so
 * its finished parts count, and the guess only within the one coming in. */
export function percent(s: Pick<Saved, "state" | "parts" | "next" | "bytes"> & { meta: Pick<SaveMeta, "size"> }): number {
  if (s.state === "done") return 100;
  const p = s.parts > 0 ? s.next / s.parts : s.meta.size > 0 ? s.bytes / s.meta.size : 0;
  return Math.min(99, Math.floor(p * 100));
}

export function stateText(s: Saved): string {
  switch (s.state) {
    case "done": return "Saved on this phone";
    case "queued": return "Waiting for its turn";
    case "expired": return "Goes on when the phone is online";
    case "failed": return s.reason === "space" ? "The phone is full"
      : s.reason === "gone" ? "The film's file has changed" : s.reason === "stopped" ? "Stopped" : "The download didn't finish";
    default:
      if (s.waiting === "wifi") return `Waiting for Wi-Fi · ${percent(s)}%`;
      if (s.waiting === "network") return `Waiting for a connection · ${percent(s)}%`;
      return `Saving ${percent(s)}%`;
  }
}

/** The choices of size: the file's own, and the smaller ones offered. */
export function choices(s: Pick<SaveOut, "size_bytes" | "watch">): { quality: string | null; label: string; size: number }[] {
  return [{ quality: null, label: "Original quality", size: s.size_bytes },
    ...(s.watch.qualities ?? []).map((q) => ({ quality: q.id, label: q.id, size: Math.min(s.size_bytes, Math.round(q.bitrate * s.watch.duration_s / 8)) }))];
}
