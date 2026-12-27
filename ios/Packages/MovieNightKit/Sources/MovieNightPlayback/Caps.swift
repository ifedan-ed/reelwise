import AVFoundation
import VideoToolbox
import MovieNightKit

/// What this iPhone plays without the server converting anything, in the
/// server's vocabulary (POST /watch `caps`). No container is listed as
/// played as a file: every film comes as HLS, its streams copied into
/// fragmented MP4 segments where the codecs fit (no conversion). AVPlayer
/// seeks in a plain MP4 file slowly: about 10 s per seek on a 17 GB film
/// whose index is at the end (Convoy, the seek probe 2026-12-11), against
/// 2.5 to 3 s for the same seek in the media service's HLS. The server
/// converts only what isn't listed: a phone that decodes HEVC gets
/// HEVC, Dolby Digital and Dolby Digital Plus reach it untouched (iOS
/// decodes them, mixes them down for the speaker, and passes them on to an
/// AirPlay receiver), and DTS or TrueHD, which no iPhone decodes, become AAC.
///
/// Only what AVPlayer is known to play is listed, so the server never sends
/// something that stays silent or black: no VP9 or WebM (AVPlayer has no
/// WebM), no Opus or FLAC (not in AVPlayer's HLS), and AV1 only on a phone
/// with an AV1 decoder (iPhone 15 Pro and later).
public enum Caps {
    /// For a copy to keep ("Save offline"): the same, and never the file
    /// itself, so every copy is an MP4 the media service made for AVPlayer
    /// (HEVC tagged hvc1, DTS and TrueHD converted).
    public static func saving() -> WatchCaps {
        var c = current()
        c.directContainers = []
        return c
    }

    public static func current() -> WatchCaps {
        var video = ["h264"]
        if VTIsHardwareDecodeSupported(kCMVideoCodecType_HEVC) { video.append("hevc") }
        if VTIsHardwareDecodeSupported(kCMVideoCodecType_AV1) { video.append("av1") }
        let audio = ["aac", "mp3", "ac3", "eac3"]
        return WatchCaps(
            // None: MP4s too are copied into HLS (cheap, nothing converted),
            // which seeks in seconds where AVPlayer's own MP4 reading did not.
            directContainers: [],
            directVideo: video,
            directAudio: audio,
            hlsVideo: video,
            hlsAudio: audio,
            // 5.1 converted sound plays everywhere: iOS mixes it down for the
            // phone's speaker and headphones and keeps it whole for AirPlay.
            audioChannels: 6
        )
    }
}
