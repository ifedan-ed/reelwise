// Copies kept on the phone (android/.../Saves.kt): files, and Android's own
// download manager fetching them. Android only: `saves` is null elsewhere.
import { requireOptionalNativeModule } from "expo";

export type SavedFile = {
  id: string;
  state: "queued" | "running" | "expired" | "failed" | "done";
  /** Failed: network, space, gone (the server has it no more) or stopped (in the notification). */
  reason: "" | "network" | "space" | "gone" | "stopped";
  /** Running, but waiting for: Wi-Fi, a network, or the next try. */
  waiting: "" | "wifi" | "network" | "retry";
  parts: number;
  next: number;
  bytes: number;
  files: string[];
  path: string;
  /** What is in its folder, whole. */
  names: string[];
  meta: string | null;
  place: string | null;
};

type Native = {
  list(): Promise<SavedFile[]>;
  start(id: string, title: string, url: string, parts: number, ext: string, headers: Record<string, string>, meta: string): Promise<void>;
  resume(id: string, url: string | null, headers: Record<string, string> | null): Promise<void>;
  fail(id: string, reason: SavedFile["reason"]): Promise<void>;
  remove(id: string): Promise<void>;
  write(id: string, name: string, text: string): Promise<void>;
  fetch(id: string, name: string, url: string, headers: Record<string, string>): Promise<void>;
  free(): Promise<number>;
  mobileData(): Promise<boolean>;
  setMobileData(on: boolean): Promise<void>;
};

export const saves = requireOptionalNativeModule<Native>("Saves");
