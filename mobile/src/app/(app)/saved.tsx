// Saved on this phone: the films and episodes kept to watch without a
// connection. Works with none at all: everything here is on the phone.
import { useEffect, useState } from "react";
import { Pressable, ScrollView, StyleSheet, Switch, Text, View } from "react-native";
import { Image } from "expo-image";
import { router } from "expo-router";
import { SafeAreaView } from "react-native-safe-area-context";

import { CopySheet } from "@/components/SaveOffline";
import { playHere } from "@/components/TitleActions";
import { Icon } from "@/components/Icon";
import { Empty, tap } from "@/components/ui";
import { bytes, percent, stateText } from "@/lib/saves/logic";
import { useFreshSaves } from "@/lib/saves/store";
import { colors, gutter } from "@/lib/theme";
import { saves } from "../../../modules/saves";

export default function SavedScreen() {
  const copies = useFreshSaves();
  const [picked, setPicked] = useState<string | null>(null);
  const [mobile, setMobile] = useState(false);
  useEffect(() => { saves?.mobileData().then(setMobile).catch(() => {}); }, []);
  const chosen = copies.find((s) => s.id === picked);
  return (
    <SafeAreaView edges={["top"]} style={{ flex: 1, backgroundColor: colors.bg }}>
      <View style={st.head}>
        <Pressable onPress={() => router.back()} style={st.back} accessibilityRole="button" accessibilityLabel="Back"><Icon name="left" /></Pressable>
        <View style={{ flex: 1 }}>
          <Text style={st.h1}>Saved on this phone</Text>
          {copies.length ? <Text style={st.sub}>{copies.length} · {bytes(copies.reduce((a, s) => a + s.bytes, 0))}</Text> : null}
        </View>
      </View>
      <ScrollView contentContainerStyle={{ padding: gutter, gap: 10, paddingBottom: 60 }}>
        <View style={st.option}>
          <Text style={[st.title, { flex: 1 }]}>Download over mobile data too</Text>
          <Switch value={mobile} testID="saved-mobile-data" trackColor={{ true: colors.accent }} thumbColor="#fff"
            onValueChange={(on) => { setMobile(on); saves?.setMobileData(on).catch(() => {}); }} />
        </View>
        {copies.map((s) => {
          const t = { media_type: s.meta.media as "movie" | "tv", tmdb_id: s.meta.tmdbId };
          const done = s.state === "done";
          const place = s.place?.position ?? 0;
          return (
            <Pressable key={s.id} style={st.row} testID={`saved-${s.meta.media}-${s.meta.tmdbId}${s.meta.episode != null ? `-${s.meta.season}-${s.meta.episode}` : ""}`}
              accessibilityRole="button" accessibilityLabel={done ? `Play ${s.meta.title}` : `${s.meta.title}, ${stateText(s)}`}
              onPress={() => { tap(); if (done) playHere(t, s.meta.season, s.meta.episode); else setPicked(s.id); }}>
              <View style={st.poster}>
                {s.names.includes("poster.jpg") ? <Image source={{ uri: `file://${s.path}/poster.jpg` }} style={StyleSheet.absoluteFill} contentFit="cover" /> : null}
              </View>
              <View style={{ flex: 1, gap: 3 }}>
                <Text style={st.title} numberOfLines={3}>{s.meta.title}</Text>
                <Text style={st.sub}>{[done ? null : stateText(s), s.bytes ? bytes(s.bytes) : null, s.meta.quality].filter(Boolean).join(" · ")}</Text>
                {!done || place > 0 ? (
                  <View style={st.bar}><View style={[st.fill, { width: `${done ? Math.min(100, (place / Math.max(1, s.meta.watch.duration_s)) * 100) : percent(s)}%` }]} /></View>
                ) : null}
              </View>
              <Pressable onPress={() => { tap(); setPicked(s.id); }} hitSlop={8} style={st.more} accessibilityRole="button" accessibilityLabel={`More for ${s.meta.title}`}>
                <Icon name="more" color={colors.text2} />
              </Pressable>
            </Pressable>
          );
        })}
        {copies.length ? null : <Empty title="Nothing saved yet" text="Save offline on a film's page, or on an episode of a season, keeps it here to watch without a connection." />}
      </ScrollView>
      {chosen ? <CopySheet copy={chosen} onClose={() => setPicked(null)} /> : null}
    </SafeAreaView>
  );
}

const st = StyleSheet.create({
  head: { flexDirection: "row", alignItems: "center", gap: 12, paddingHorizontal: gutter, paddingTop: 10 },
  back: { width: 44, height: 44, borderRadius: 22, backgroundColor: "rgba(255,255,255,0.07)", borderWidth: 1, borderColor: colors.line, alignItems: "center", justifyContent: "center" },
  h1: { color: colors.text, fontSize: 24, fontWeight: "800" },
  sub: { color: colors.text3, fontSize: 14 },
  option: { flexDirection: "row", alignItems: "center", gap: 12, minHeight: 48 },
  row: { flexDirection: "row", alignItems: "center", gap: 12, backgroundColor: colors.surface, borderWidth: 1, borderColor: colors.line, borderRadius: 15, padding: 10 },
  poster: { width: 60, height: 90, borderRadius: 10, overflow: "hidden", backgroundColor: colors.surface2 },
  title: { color: colors.text, fontSize: 15.5, fontWeight: "700" },
  bar: { height: 4, borderRadius: 2, backgroundColor: colors.line2, overflow: "hidden", marginTop: 4 },
  fill: { height: "100%", backgroundColor: colors.accent },
  more: { width: 40, height: 44, alignItems: "center", justifyContent: "center" },
});
