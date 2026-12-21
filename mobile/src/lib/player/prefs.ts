// One subtitle size and each file track's timing. Cleared at sign-out.
import AsyncStorage from "@react-native-async-storage/async-storage";
import type { Delays } from "./timing";
import { timingKey } from "./timing";

const PREFIX = "mn:player:";
const oldKey = (media: string, tmdbId: number) => `${PREFIX}subdelay:${media}:${tmdbId}`;
const SIZE_KEY = `${PREFIX}subsize`;

async function read(key: string): Promise<number | null> {
  try {
    const v = await AsyncStorage.getItem(key);
    const n = v == null ? NaN : Number(v);
    return Number.isFinite(n) ? n : null;
  } catch {
    return null;
  }
}

export async function loadPlayerPrefs(media: string, tmdbId: number, season: number | null, episode: number | null) {
  const [raw, previous, size] = await Promise.all([
    AsyncStorage.getItem(timingKey(media, tmdbId, season, episode)).catch(() => null),
    read(oldKey(media, tmdbId)), read(SIZE_KEY),
  ]);
  return { raw, previous, size: size ?? 1 };
}

export function saveDelays(media: string, tmdbId: number, season: number | null, episode: number | null, values: Delays) {
  const key = timingKey(media, tmdbId, season, episode);
  AsyncStorage.setItem(key, JSON.stringify(values))
    .then(() => AsyncStorage.removeItem(oldKey(media, tmdbId)))
    .catch(() => {});
}

export function saveSize(size: number) {
  AsyncStorage.setItem(SIZE_KEY, String(size)).catch(() => {});
}

export async function clearPlayerPrefs() {
  try {
    const keys = (await AsyncStorage.getAllKeys()).filter((k) => k.startsWith(PREFIX));
    if (keys.length) await AsyncStorage.multiRemove(keys);
  } catch { /* nothing kept */ }
}
