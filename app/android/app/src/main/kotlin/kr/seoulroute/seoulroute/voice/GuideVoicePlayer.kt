package kr.seoulroute.seoulroute.voice

import android.content.res.AssetManager
import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioTrack
import android.os.Handler
import android.os.Looper
import android.util.Log
import java.util.concurrent.Executors
import kotlin.math.roundToInt

/**
 * 앱에 담은 목소리로 안내를 읽는다(lib/guide/voice/app_voice_speaker.dart). 문장은 받은 순서대로 읽고, 앞 문장이 나오는
 * 동안 다음 소리를 미리 만든다. 결과는 메인 스레드로 알린다.
 */
class GuideVoicePlayer(private val assets: AssetManager) {
    private val synthesis = Executors.newSingleThreadExecutor()
    private val playback = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())
    private var synthesizer: SpeechSynthesizer? = null // synthesis 스레드에서만 쓴다

    // stop() 이 올린다. 그 전에 맡은 문장은 이 값이 달라진 것을 보고 그만둔다.
    @Volatile private var generation = 0

    /** 모델과 목소리를 미리 읽어 첫 문장이 늦지 않게 한다. 그 목소리를 쓸 수 없으면 거짓을 알린다. */
    fun prepare(voiceId: String, onDone: (Boolean) -> Unit) {
        synthesis.execute {
            val ready = SpeechSynthesizer.isInstalled(assets) &&
                runSafely { loadSynthesizer().prepareVoice(voiceId) }
            main.post { onDone(ready) }
        }
    }

    /** [pitch] 배만큼 높은 소리로 읽는다. 다 읽었거나 멈춘 뒤에 알리고, 소리를 만들지 못했을 때만 거짓이다. */
    fun speak(
        text: String,
        voiceId: String,
        speed: Float,
        pitch: Float,
        onDone: (Boolean) -> Unit
    ) {
        val current = generation
        synthesis.execute {
            val succeeded = runSafely {
                for (sentence in text.split(SENTENCE_END)) {
                    if (current != generation) break
                    // 빨리 재생해 높이를 올리므로 그만큼 천천히 말하게 만든다.
                    val samples = loadSynthesizer().synthesize(
                        sentence,
                        voiceId,
                        NORMAL_SPEED * speed / pitch
                    )
                    playback.execute { runSafely { play(samples, pitch, current) } }
                }
            }
            playback.execute { main.post { onDone(succeeded) } }
        }
    }

    /** 읽던 문장과 기다리던 문장을 버린다. */
    fun stop() {
        generation++
    }

    /** 이미 맡은 문장의 소리를 다 만든 뒤 모델을 메모리에서 내린다. 다음에 읽을 때 다시 올린다. */
    fun unload() {
        synthesis.execute {
            synthesizer?.close()
            synthesizer = null
        }
    }

    /** 멈추고 스레드까지 끝낸다. 그 뒤에는 쓸 수 없다. */
    fun release() {
        stop()
        unload()
        // 맡아 둔 speak 가 끝에 playback 을 쓴다. 먼저 닫으면 그 자리에서 예외가 나 앱이 꺼진다.
        synthesis.execute { playback.shutdown() }
        synthesis.shutdown()
    }

    private fun loadSynthesizer(): SpeechSynthesizer =
        synthesizer ?: SpeechSynthesizer(assets).also { synthesizer = it }

    private fun play(samples: FloatArray, pitch: Float, current: Int) {
        if (samples.isEmpty() || current != generation) return
        val track = createTrack((SpeechSynthesizer.SAMPLE_RATE * pitch).roundToInt())
        try {
            track.play()
            // 버퍼만큼의 무음을 이어 쓰면, 쓰기가 끝났을 때 말소리는 모두 재생된 뒤다.
            for (part in listOf(samples, FloatArray(track.bufferSizeInFrames))) {
                var written = 0
                while (written < part.size && current == generation) {
                    val count = minOf(WRITE_FRAMES, part.size - written)
                    val accepted = track.write(part, written, count, AudioTrack.WRITE_BLOCKING)
                    if (accepted <= 0) return
                    written += accepted
                }
            }
        } finally {
            track.release()
        }
    }

    private fun createTrack(sampleRate: Int): AudioTrack {
        val format = AudioFormat.Builder()
            .setEncoding(AudioFormat.ENCODING_PCM_FLOAT)
            .setSampleRate(sampleRate)
            .setChannelMask(AudioFormat.CHANNEL_OUT_MONO)
            .build()
        return AudioTrack.Builder()
            .setAudioAttributes(
                AudioAttributes.Builder()
                    .setUsage(AudioAttributes.USAGE_ASSISTANCE_NAVIGATION_GUIDANCE)
                    .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
                    .build()
            )
            .setAudioFormat(format)
            .setBufferSizeInBytes(
                AudioTrack.getMinBufferSize(
                    sampleRate,
                    AudioFormat.CHANNEL_OUT_MONO,
                    AudioFormat.ENCODING_PCM_FLOAT
                )
            )
            .build()
    }

    /** 모델과 소리 장치의 실패로 앱이 꺼지지 않게 한다. 안내는 소리 없이도 이어져야 한다. */
    private fun runSafely(action: () -> Unit): Boolean = try {
        action()
        true
    } catch (e: Exception) {
        Log.e(TAG, "안내 음성 실패", e)
        false
    }

    private companion object {
        const val TAG = "GuideVoicePlayer"
        const val NORMAL_SPEED = 1.05f // Supertone 예제의 기본 빠르기
        const val WRITE_FRAMES = 2_048
        val SENTENCE_END = Regex("(?<=[.!?])\\s+")
    }
}
