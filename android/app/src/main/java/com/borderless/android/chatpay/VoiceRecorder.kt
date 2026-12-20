package com.borderless.android.chatpay

import android.content.Context
import android.media.MediaPlayer
import android.media.MediaRecorder
import android.os.Build
import java.io.File
import java.util.UUID

/** One finished recording: where it is, how long it ran, and the loudness bars for its bubble. */
data class Recording(val file: File, val durationMs: Long, val waveform: List<Float>)

object Waveform {
    const val BARS = 40

    /**
     * Loudness per slice of the recording, scaled so the loudest bar is full height (iOS `VoiceWaveform`).
     * A recording too short to fill every bar is spread out; silence stays a flat, quiet line.
     */
    fun bars(amplitudes: List<Int>, count: Int = BARS): List<Float> {
        val n = amplitudes.size
        if (n == 0) return List(count) { 0.1f }
        val peak = amplitudes.max().coerceAtLeast(1)
        return List(count) { i ->
            val from = (i * n / count).coerceAtMost(n - 1)
            val to = ((i + 1) * n / count).coerceAtLeast(from + 1).coerceAtMost(n)
            (amplitudes.subList(from, to).average().toFloat() / peak).coerceIn(0.1f, 1f)
        }
    }
}

/** Records a voice note to the app's cache as AAC. Needs RECORD_AUDIO, which the caller has already been granted. */
class VoiceRecorder(private val context: Context) {
    private var recorder: MediaRecorder? = null
    private var file: File? = null
    private var startedAt = 0L
    private val levels = mutableListOf<Int>()

    val isRecording get() = recorder != null
    val elapsedMs get() = if (recorder == null) 0L else System.currentTimeMillis() - startedAt

    fun start(): Boolean {
        if (recorder != null) return true
        val out = File(context.cacheDir, "voice-${UUID.randomUUID()}.m4a")
        @Suppress("DEPRECATION")
        val r = if (Build.VERSION.SDK_INT >= 31) MediaRecorder(context) else MediaRecorder()
        return try {
            r.setAudioSource(MediaRecorder.AudioSource.MIC)
            r.setOutputFormat(MediaRecorder.OutputFormat.MPEG_4)
            r.setAudioEncoder(MediaRecorder.AudioEncoder.AAC)
            r.setAudioSamplingRate(44_100); r.setAudioEncodingBitRate(64_000)
            r.setOutputFile(out.absolutePath)
            r.prepare(); r.start()
            recorder = r; file = out; startedAt = System.currentTimeMillis(); levels.clear(); true
        } catch (_: Exception) {
            runCatching { r.release() }; out.delete(); false
        }
    }

    /** Called about ten times a second while recording: the loudness since the last call. */
    fun sample(): Int = (recorder?.maxAmplitude ?: 0).also { if (recorder != null) levels += it }

    /** Stops and keeps the recording; null if it was too short to be a message. */
    fun finish(minimumMs: Long = 500): Recording? {
        val r = recorder ?: return null
        val out = file
        val duration = elapsedMs
        recorder = null; file = null
        val ok = runCatching { r.stop() }.isSuccess
        r.release()
        if (!ok || out == null || duration < minimumMs) { out?.delete(); return null }
        return Recording(out, duration, Waveform.bars(levels.toList()))
    }

    fun cancel() {
        val r = recorder
        val out = file
        recorder = null; file = null
        if (r != null) { runCatching { r.stop() }; r.release() }
        out?.delete()
    }
}

/** Plays one voice note at a time. [playingId] is the message that is sounding, null when quiet. */
class VoicePlayer {
    private var player: MediaPlayer? = null
    var playingId: String? = null
        private set
    var onChange: () -> Unit = {}

    fun toggle(id: String, path: String) {
        if (playingId == id) { stop(); return }
        stop()
        val p = MediaPlayer()
        try {
            p.setDataSource(path); p.prepare()
            p.setOnCompletionListener { stop() }
            p.start()
            player = p; playingId = id
        } catch (_: Exception) { runCatching { p.release() } }
        onChange()
    }

    /** 0..1 through the current note. */
    fun progress(): Float = player?.let { if (it.duration > 0) it.currentPosition.toFloat() / it.duration else 0f } ?: 0f

    fun stop() {
        player?.let { runCatching { it.stop() }; it.release() }
        player = null; playingId = null
        onChange()
    }
}
