// Everything behind sign-in: the tabs, and the pages opened from them; and,
// before them, "Who's watching?" on an account with more than one profile
// (lib/profiles decides when).
import { useEffect } from "react";
import { View } from "react-native";
import { useQuery } from "@tanstack/react-query";
import { Stack } from "expo-router";

import { api } from "@/lib/api";
import { checkProfiles, useProfileGate } from "@/lib/profiles";
import { loadOwner, setOwner } from "@/lib/saves/store";
import { colors } from "@/lib/theme";
import { useReportTimeZone } from "@/lib/timeZone";
import type { MeOut } from "@/lib/types";

export const unstable_settings = { anchor: "(tabs)" };

export default function AppLayout() {
  useReportTimeZone(); // signed in: this person's days follow the phone's zone
  const gate = useProfileGate();
  useEffect(() => { checkProfiles(); loadOwner(); }, []);
  // The saved copies are the profile's in use.
  const me = useQuery({ queryKey: ["me"], queryFn: () => api.get<MeOut>("/api/v1/me") });
  const profile = me.isFetchedAfterMount ? me.data?.profile.id : undefined;
  useEffect(() => { if (profile != null) setOwner(profile); }, [profile]);
  // A blank page for the moment the answer takes (at most a few seconds,
  // lib/profiles), so Home doesn't flash up before the picker.
  if (gate.state === "checking") return <View style={{ flex: 1, backgroundColor: colors.bg }} />;
  const picking = gate.state === "pick";
  return (
    <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: colors.bg }, animation: "slide_from_right" }}>
      {/* While the picker shows, nothing else can be reached: the tabs and
          pages are mounted again, fresh, for the profile picked. */}
      <Stack.Protected guard={!picking}>
        <Stack.Screen name="(tabs)" />
        {/* The player: full screen, no swipe back (the lock is for touches
            that aren't meant), system bars hidden. */}
        <Stack.Screen name="watch/[media]/[id]" options={{
          animation: "fade", gestureEnabled: false, statusBarHidden: true, navigationBarHidden: true, contentStyle: { backgroundColor: "#000" },
        }} />
      </Stack.Protected>
      <Stack.Protected guard={picking}>
        <Stack.Screen name="who" options={{ animation: "fade", gestureEnabled: false }} />
      </Stack.Protected>
    </Stack>
  );
}
