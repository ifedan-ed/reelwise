package com.example.movienight.tv.player

import android.net.Uri
import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.UnstableApi
import androidx.media3.extractor.Extractor
import androidx.media3.extractor.ExtractorOutput
import androidx.media3.extractor.ExtractorsFactory
import androidx.media3.extractor.SniffFailure
import androidx.media3.extractor.TrackOutput

/*
 * FLAC in an MKV, handed to the TV's decoder the way Media3 hands it a
 * .flac file's.
 *
 * An MKV's FLAC track carries the stream's whole FLAC header (its
 * CodecPrivate): the "fLaC" marker and every metadata block the encoder
 * wrote. Media3's Matroska reader passes all of it to the decoder as its
 * setup data (csd-0). Usually that is the 34-byte stream info and a short
 * comment, but some Blu-ray remuxes keep a seek table and padding there:
 * The Office (US) S01E05 has a 40 KB seek table and 64 KB of padding, a
 * 105,896-byte header (Rain Man's is 80 KB). MediaCodec copies csd-0 into
 * one of the decoder's input buffers before the first sample. Android 11's
 * FLAC decoder, OMX.google.flac.decoder (the NVIDIA SHIELD's Android, and
 * the Android 11 emulator's), has input buffers smaller than that, so
 * MediaCodec::queueCSDInputBuffer fails with -22 and Media3 stops with an
 * IllegalArgumentException from dequeueInputBuffer: "The stream stopped"
 * on the SHIELD in 2.2.2 (2026-12-06), reproduced on the Android 11
 * emulator by the walk office-flac. Android 14's Codec2 decoder grows its
 * buffers to fit, which is why the Android 14 walks played these files.
 *
 * The decoder needs only the stream info: Media3's own FLAC reader gives it
 * exactly "fLaC" plus that block, marked as the last one, with
 * the input buffer size set from the stream info's largest frame
 * (FlacStreamMetadata.getFormat), and drops the rest. The rewrite below
 * does the same for a FLAC track in any container; the Matroska reader
 * does neither.
 */

/** "fLaC", the FLAC stream marker. */
private val FLAC_MARKER = byteArrayOf(0x66, 0x4c, 0x61, 0x43)

/** The marker, one metadata block header and the 34-byte stream info. */
private const val STREAM_INFO_HEADER_BYTES = 4 + 4 + 34

/** The stream info block's type, and the header bit that marks the last block. */
private const val STREAM_INFO_TYPE = 0
private const val LAST_BLOCK_FLAG = 0x80

/**
 * [header] (a FLAC track's setup data) cut to the marker and the stream
 * info, that block marked as the last; null when there is nothing to cut
 * (already that short) or it isn't a FLAC header that starts with its
 * stream info, which is then left as it is.
 */
fun flacStreamInfoOnly(header: ByteArray): ByteArray? {
    if (header.size <= STREAM_INFO_HEADER_BYTES) return null
    for (i in FLAC_MARKER.indices) if (header[i] != FLAC_MARKER[i]) return null
    val blockHeader = header[4].toInt() and 0xff
    val length = ((header[5].toInt() and 0xff) shl 16) or ((header[6].toInt() and 0xff) shl 8) or (header[7].toInt() and 0xff)
    if (blockHeader and 0x7f != STREAM_INFO_TYPE || length != 34) return null
    return header.copyOf(STREAM_INFO_HEADER_BYTES).also { it[4] = (it[4].toInt() or LAST_BLOCK_FLAG).toByte() }
}

/** The stream info's largest frame in bytes (0 when the encoder didn't know). */
fun flacMaxFrameSize(header: ByteArray): Int {
    if (header.size < STREAM_INFO_HEADER_BYTES) return 0
    // The stream info after the 8 bytes of marker and block header: min and
    // max block size (2 bytes each), min frame size (3), max frame size (3).
    val at = 8 + 2 + 2 + 3
    return ((header[at].toInt() and 0xff) shl 16) or ((header[at + 1].toInt() and 0xff) shl 8) or (header[at + 2].toInt() and 0xff)
}

/** [this] as the decoder should get it: a FLAC track's setup data cut to
 * the stream info and its input size set; any other format unchanged. */
@OptIn(UnstableApi::class)
fun Format.forDecoder(): Format {
    if (sampleMimeType != MimeTypes.AUDIO_FLAC || initializationData.size != 1) return this
    val header = initializationData[0]
    val cut = flacStreamInfoOnly(header)
    val frame = flacMaxFrameSize(header)
    val input = if (maxInputSize == Format.NO_VALUE && frame > 0) frame else maxInputSize
    if (cut == null && input == maxInputSize) return this
    return buildUpon().setInitializationData(listOf(cut ?: header)).setMaxInputSize(input).build()
}

/**
 * [inner]'s extractors, each passing its audio formats through
 * [forDecoder] before the player sees them. Everything else (sniffing,
 * reading, seeking, the samples) is the inner extractor's own.
 */
@OptIn(UnstableApi::class)
class DecoderReadyExtractorsFactory(private val inner: ExtractorsFactory) : ExtractorsFactory {
    override fun createExtractors(): Array<Extractor> = inner.createExtractors().map(::wrap).toTypedArray()
    override fun createExtractors(uri: Uri, responseHeaders: Map<String, List<String>>): Array<Extractor> =
        inner.createExtractors(uri, responseHeaders).map(::wrap).toTypedArray()

    private fun wrap(e: Extractor): Extractor = DecoderReadyExtractor(e)
}

@OptIn(UnstableApi::class)
private class DecoderReadyExtractor(private val inner: Extractor) : Extractor by inner {
    override fun init(output: ExtractorOutput) = inner.init(DecoderReadyOutput(output))
    // Media3 looks through a wrapper to the extractor doing the work (its
    // name in errors, the MP3 reader's own settings).
    override fun getUnderlyingImplementation(): Extractor = inner.underlyingImplementation
    override fun getSniffFailureDetails(): List<SniffFailure> = inner.sniffFailureDetails
}

@OptIn(UnstableApi::class)
private class DecoderReadyOutput(private val inner: ExtractorOutput) : ExtractorOutput by inner {
    override fun track(id: Int, type: Int): TrackOutput =
        inner.track(id, type).let { if (type == C.TRACK_TYPE_AUDIO) DecoderReadyTrack(it) else it }
}

@OptIn(UnstableApi::class)
private class DecoderReadyTrack(private val inner: TrackOutput) : TrackOutput by inner {
    override fun format(format: Format) = inner.format(format.forDecoder())
}
