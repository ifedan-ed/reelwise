// The file's track numbers start over for each episode. Downloaded subtitles
// have their own IDs and delays on the server.
import type { OnlineSubtitle } from "../types";
import type { SubKey } from "./logic";

export type Delays = Record<number, number>;

export function timingKey(media: string, id: number, season: number | null, episode: number | null) {
  return `mn:player:delays:${media}:${id}:${season ?? "-"}:${episode ?? "-"}`;
}

export function parseDelays(raw: string | null): Delays {
  const values: Delays = {};
  if (!raw) return values;
  try {
    const data: unknown = JSON.parse(raw);
    if (!data || typeof data !== "object" || Array.isArray(data)) return values;
    for (const [k, d] of Object.entries(data)) {
      if (/^(0|[1-9]\d*)$/.test(k) && typeof d === "number" && Number.isFinite(d)) values[Number(k)] = d;
    }
  } catch { /* an incomplete record starts with no adjustments */ }
  return values;
}

export function initialDelays(raw: string | null, previous: number | null, selected: SubKey | null): Delays {
  if (raw === null && previous && Number.isFinite(previous) && typeof selected === "number") {
    return { [selected]: previous };
  }
  return parseDelays(raw);
}

export function changeDelay(delays: Delays, index: number, seconds: number): Delays {
  const next = { ...delays };
  if (seconds) next[index] = seconds;
  else delete next[index];
  return next;
}

export function delayFor(key: SubKey | null, local: Delays, online: OnlineSubtitle[]): number {
  if (key == null) return 0;
  if (typeof key === "number") return local[key] ?? 0;
  return online.find((s) => key === `o${s.id}`)?.delay_s ?? 0;
}
