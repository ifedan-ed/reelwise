// "Save offline" on a film's page and on each episode of a season page: the
// choice of size, how far it is, and removing it. Shown only for a title in
// the library, on a server that can (features.save_offline of /api/v1/me),
// on a phone that has the app's own player.
import { useState } from "react";
import { ActivityIndicator, Pressable, StyleSheet, Text, View } from "react-native";
import { useQuery } from "@tanstack/react-query";

import { api } from "../lib/api";
import { bytes, choices, stateText, type Saved, type SaveTarget } from "../lib/saves/logic";
import { again, askSave, begin, canSave, remove, useSaved } from "../lib/saves/store";
import { colors } from "../lib/theme";
import { useTitleState } from "../lib/titleState";
import type { MeOut, SaveOut } from "../lib/types";
import { Icon } from "./Icon";
import { Sheet } from "./Sheet";
import type { T } from "./TitleActions";
import { Button, tap, useToast } from "./ui";

export function SaveOffline({ t, name, poster, season = null, episode = null, small }: {
  t: T; name: string; poster: string | null; season?: number | null; episode?: number | null; small?: boolean;
}) {
  const target: SaveTarget = { media: t.media_type, tmdbId: t.tmdb_id, season, episode };
  const copy = useSaved(target);
  const inLibrary = !!useTitleState(t.key).in_library;
  const me = useQuery({ queryKey: ["me"], queryFn: () => api.get<MeOut>("/api/v1/me") });
  const toast = useToast();
  const [offer, setOffer] = useState<SaveOut | null>(null);
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  if (!canSave || (!copy && (!inLibrary || !me.data?.features.save_offline))) return null;

  const press = async () => {
    if (busy) return;
    if (copy) { setOpen(true); return; }
    setBusy(true);
    try { setOffer(await askSave(target)); } catch (e) { toast((e as Error).message, { error: true }); }
    setBusy(false);
  };
  const choose = async (quality: string | null) => {
    if (!offer || busy) return;
    setBusy(true);
    try {
      await begin(target, offer, quality, name, poster);
      setOffer(null);
    } catch (e) { setOffer(null); toast((e as Error).message, { error: true }); }
    setBusy(false);
  };

  const label = copy ? stateText(copy) : "Save offline";
  const icon = copy?.state === "done" ? "check" : copy?.state === "failed" ? "info" : "download";
  const id = `save-offline${episode != null ? `-${episode}` : ""}`;
  return (
    <>
      {small ? (
        <Pressable onPress={() => { tap(); press(); }} disabled={busy} style={[st.chip, copy?.state === "done" && st.on]} testID={id}
          accessibilityRole="button" accessibilityLabel={episode != null ? `Episode ${episode}: ${label}` : label}>
          {busy ? <ActivityIndicator size="small" color={colors.text2} /> : <Icon name={icon} size={15} color={copy?.state === "done" ? colors.accent : colors.text2} />}
          <Text style={[st.text, copy?.state === "done" && { color: colors.accent }]}>{label}</Text>
        </Pressable>
      ) : <Button icon={icon} label={label} busy={busy && !offer} onPress={press} testID={id} style={{ marginTop: 10 }} />}
      {offer ? (
        <Sheet visible onClose={() => setOffer(null)} title="Save offline" sub={`${offer.watch.title}${choices(offer).length > 1 ? ". A smaller size takes longer to prepare." : ""}`}>
          <View style={{ gap: 8 }}>
            {choices(offer).map((c) => (
              <Button key={c.label} label={`${c.label} · ${offer.parts > 0 || c.quality ? "up to " : ""}${bytes(c.size)}`} disabled={busy}
                testID={`save-${c.quality ?? "original"}`} onPress={() => choose(c.quality)} />
            ))}
            {busy ? <ActivityIndicator color={colors.accent} /> : null}
          </View>
        </Sheet>
      ) : null}
      {open && copy ? <CopySheet copy={copy} onClose={() => setOpen(false)} /> : null}
    </>
  );
}

/** One copy: what it is doing, Try again when it failed, and Remove. */
export function CopySheet({ copy, onClose }: { copy: Saved; onClose: () => void }) {
  const toast = useToast();
  return (
    <Sheet visible onClose={onClose} title={copy.meta.title} sub={`${stateText(copy)} · ${bytes(copy.bytes)}`}>
      <View style={{ gap: 8 }}>
        {copy.state === "failed" && copy.reason !== "gone" ? (
          <Button kind="request" icon="refresh" label="Try again" testID="saved-again"
            onPress={async () => { onClose(); const why = await again(copy); if (why) toast(why, { error: true }); }} />
        ) : null}
        <Button kind="danger" icon="trash" label={copy.state === "done" ? "Remove from this phone" : "Stop and remove"} testID="saved-remove"
          onPress={() => { onClose(); remove(copy); }} />
      </View>
    </Sheet>
  );
}

const st = StyleSheet.create({
  chip: { alignSelf: "flex-start", flexDirection: "row", alignItems: "center", gap: 5, height: 36, paddingHorizontal: 12, marginTop: 6, borderRadius: 999, backgroundColor: "rgba(255,255,255,0.07)", borderWidth: 1, borderColor: colors.line },
  on: { backgroundColor: colors.accentSoft, borderColor: "rgba(245,183,59,0.45)" },
  text: { color: colors.text2, fontWeight: "600", fontSize: 13.5 },
});
