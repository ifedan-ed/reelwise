package com.example.movienight.tv.player

import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.extractor.Extractor
import androidx.media3.extractor.ExtractorInput
import androidx.media3.extractor.ExtractorOutput
import androidx.media3.extractor.ExtractorsFactory
import androidx.media3.extractor.PositionHolder
import androidx.media3.extractor.SeekMap
import androidx.media3.extractor.TrackOutput
import androidx.media3.extractor.DiscardingTrackOutput
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test

class FlacHeaderTest {
    /** A 34-byte stream info: block sizes 4096, frame sizes 14 to 0x002a1f
     * (10,783 bytes), 48 kHz, stereo, 16 bits (the rest as an encoder writes it). */
    private val streamInfo = byteArrayOf(
        0x10, 0x00, 0x10, 0x00, 0x00, 0x00, 0x0e, 0x00, 0x2a, 0x1f,
        0x0b, 0xb8.toByte(), 0x00, 0xf0.toByte(), 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
        0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88.toByte(), 0x99.toByte(), 0xaa.toByte(), 0xbb.toByte(), 0xcc.toByte(), 0xdd.toByte(), 0xee.toByte(),
    )

    private fun block(type: Int, last: Boolean, body: ByteArray): ByteArray =
        byteArrayOf((type or if (last) 0x80 else 0).toByte(), (body.size shr 16).toByte(), (body.size shr 8).toByte(), body.size.toByte()) + body

    private val marker = "fLaC".toByteArray()

    /** As in The Office (US) S01E05's MKV: stream info, a 40,266-byte seek
     * table, a comment and 64 KB of padding, 105,896 bytes in all. */
    private val officeHeader = marker + block(0, false, streamInfo) + block(3, false, ByteArray(40266)) +
        block(4, false, ByteArray(40)) + block(1, true, ByteArray(65536))

    @Test fun theOfficeHeaderIsCutToTheStreamInfo() {
        assertEquals(105_896, officeHeader.size)
        val cut = flacStreamInfoOnly(officeHeader)!!
        assertEquals(42, cut.size)
        assertArrayEquals(marker, cut.copyOf(4))
        // The stream info is now the last block (as Media3's FLAC reader marks it).
        assertEquals(0x80, cut[4].toInt() and 0xff)
        assertEquals(listOf(0, 0, 34), (5..7).map { cut[it].toInt() and 0xff })
        assertArrayEquals(streamInfo, cut.copyOfRange(8, 42))
    }

    @Test fun aHeaderOfOnlyTheStreamInfoIsLeftAlone() {
        assertNull(flacStreamInfoOnly(marker + block(0, true, streamInfo)))
    }

    @Test fun whatIsNotAFlacHeaderIsLeftAlone() {
        assertNull(flacStreamInfoOnly(ByteArray(200)))
        // A header that doesn't start with its stream info isn't guessed at.
        assertNull(flacStreamInfoOnly(marker + block(4, false, ByteArray(40)) + block(0, true, streamInfo)))
        // A stream info of the wrong length.
        assertNull(flacStreamInfoOnly(marker + block(0, false, ByteArray(30)) + block(1, true, ByteArray(20))))
    }

    @Test fun theLargestFrameIsReadFromTheStreamInfo() {
        assertEquals(0x002a1f, flacMaxFrameSize(officeHeader))
        assertEquals(0, flacMaxFrameSize(ByteArray(10)))
    }

    private fun flac(header: ByteArray, maxInput: Int = Format.NO_VALUE) = Format.Builder()
        .setSampleMimeType(MimeTypes.AUDIO_FLAC).setChannelCount(2).setSampleRate(48_000)
        .setInitializationData(listOf(header)).setMaxInputSize(maxInput).build()

    @Test fun aFlacFormatGetsTheCutHeaderAndItsInputSize() {
        val f = flac(officeHeader).forDecoder()
        assertEquals(1, f.initializationData.size)
        assertEquals(42, f.initializationData[0].size)
        assertEquals(0x002a1f, f.maxInputSize)
        assertEquals(48_000, f.sampleRate)
        // An input size the extractor set is kept.
        assertEquals(50_000, flac(officeHeader, 50_000).forDecoder().maxInputSize)
    }

    @Test fun otherFormatsAreUnchanged() {
        val aac = Format.Builder().setSampleMimeType(MimeTypes.AUDIO_AAC).setInitializationData(listOf(ByteArray(2))).build()
        assertSame(aac, aac.forDecoder())
        val shortFlac = flac(marker + block(0, true, streamInfo), maxInput = 0x002a1f)
        assertSame(shortFlac, shortFlac.forDecoder())
    }

    /** An extractor that declares one video and one FLAC track, as the MKV's. */
    private class TwoTracks : Extractor {
        lateinit var out: ExtractorOutput
        override fun sniff(input: ExtractorInput) = true
        override fun init(output: ExtractorOutput) { out = output }
        override fun read(input: ExtractorInput, seekPosition: PositionHolder) = Extractor.RESULT_END_OF_INPUT
        override fun seek(position: Long, timeUs: Long) {}
        override fun release() {}
    }

    private class Capture : ExtractorOutput {
        val formats = mutableMapOf<Int, Format>()
        override fun track(id: Int, type: Int): TrackOutput = object : TrackOutput by DiscardingTrackOutput() {
            override fun format(format: Format) { formats[id] = format }
        }
        override fun endTracks() {}
        override fun seekMap(seekMap: SeekMap) {}
    }

    @Test fun theFactoryHandsTheAudioTrackTheCutHeader() {
        val inner = TwoTracks()
        val e = DecoderReadyExtractorsFactory(ExtractorsFactory { arrayOf(inner) }).createExtractors().single()
        // Media3 sees the extractor doing the work.
        assertSame(inner, e.underlyingImplementation)
        val capture = Capture()
        e.init(capture)
        val video = Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H264).setInitializationData(listOf(ByteArray(46))).build()
        inner.out.track(1, C.TRACK_TYPE_VIDEO).format(video)
        inner.out.track(2, C.TRACK_TYPE_AUDIO).format(flac(officeHeader))
        assertSame(video, capture.formats[1])
        assertEquals(42, capture.formats[2]!!.initializationData[0].size)
    }
}
