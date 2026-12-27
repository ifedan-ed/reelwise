#!/usr/bin/env bash
# Makes the two parts MovieNightTests/SavedFilmTests joins: a 60 s film of
# 160 x 90 with sound, in fragmented MP4 as the media service makes a saved
# copy whose streams fit (engine/ffargs.go): copied with -copyts
# -start_at_zero, frag_discont, no sidx, no edit list, a keyframe and a
# segment every 2 s, and the second part from another ffmpeg run, as after a
# break. Every frame carries its own number, 16 black or white squares along
# the top (HLSClockTests reads them).
#   ios/scripts/saved-test-film.sh ios/MovieNightTests/Fixtures
set -euo pipefail
mkdir -p "${1:?output folder}"
out="$(cd "$1" && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cd "$work"
ffmpeg -nostdin -loglevel error -y \
  -f lavfi -i "color=gray:s=160x90:r=25:d=60,format=gray,geq=lum='if(lt(Y\,10)\,255*mod(floor(N/pow(2\,floor(X/10)))\,2)\,128)'" \
  -f lavfi -i "sine=f=440:r=48000:d=60" -c:v libx264 -preset slow -crf 26 -pix_fmt yuv420p \
  -x264-params keyint=50:min-keyint=50:scenecut=0 -c:a aac -b:a 24k -ac 1 clip.mkv
run() {
  local start=$1 at=$(( $1 * 2 )) ss=()
  [ "$at" -gt 0 ] && ss=(-ss "$at.5") # the keyframe at $at, not the one before
  ffmpeg -nostdin -loglevel error -fflags +genpts "${ss[@]}" -copyts -start_at_zero -i clip.mkv -map 0:v -c:v copy \
    -bsf:v 'setts=pts=PTS:dts=if(lt(DTS\,N)*lte(TB\,0.002)\,N\,DTS):duration=if(gte(NEXT_DTS\,DTS)\,NEXT_DTS-DTS\,DURATION)' \
    -map 0:a -c:a copy -bsf:a 'noise=drop=between(pts\,-8192\,-1)' -avoid_negative_ts disabled -map_metadata -1 \
    -f hls -hls_time 2 -hls_segment_type fmp4 \
    -hls_segment_options movflags=+frag_discont+skip_sidx:use_editlist=0:avoid_negative_ts=disabled \
    -hls_fmp4_init_filename "init$start.mp4" -start_number "$start" -hls_flags independent_segments -hls_list_size 0 \
    -hls_segment_filename "r$start-%d.m4s" "r$start.m3u8"
}
run 0
run 15
# An empty box first, as a part that waited its turn is answered.
cat init0.mp4 $(seq -f 'r0-%g.m4s' 0 14) > "$out/saved-part0.mp4"
{ printf '\0\0\0\010free'; cat $(seq -f 'r15-%g.m4s' 15 29); } > "$out/saved-part1.mp4"
ls -l "$out"
