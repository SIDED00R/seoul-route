package kr.seoulroute.seoulroute.voice

import ai.onnxruntime.OnnxTensor
import ai.onnxruntime.OrtEnvironment
import ai.onnxruntime.OrtSession
import android.content.res.AssetManager
import java.io.FileInputStream
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.nio.FloatBuffer
import java.nio.LongBuffer
import java.nio.channels.FileChannel
import java.text.Normalizer
import java.util.Random
import kotlin.math.abs
import org.json.JSONArray

/**
 * 앱에 담은 Supertonic 3 모델(tool/build_voice_assets.py 가 만든 assets/voice)로 한국어 문장을 소리로 바꾼다. 계산 순서와
 * 문장 앞뒤 표시는 Supertone 예제 코드(MIT)를 따른다. 스레드 하나에서만 부른다.
 */
class SpeechSynthesizer(private val assets: AssetManager) : AutoCloseable {
    private class Voice(val timbre: OnnxTensor, val duration: OnnxTensor)

    private val environment = OrtEnvironment.getEnvironment()
    private val options = OrtSession.SessionOptions().apply { setIntraOpNumThreads(THREAD_COUNT) }
    private val durationPredictor = openSession("duration_predictor")
    private val textEncoder = openSession("text_encoder")
    private val vectorEstimator = openSession("vector_estimator")
    private val vocoder = openSession("vocoder")
    private val symbolIds = JSONArray(
        assets.open("$DIRECTORY/unicode_indexer.json").bufferedReader().use { it.readText() }
    )
    private val voices = mutableMapOf<String, Voice>()
    private val random = Random()

    /** 목소리 파일을 읽어 둔다. 파일이 없으면 예외를 던진다. */
    fun prepareVoice(id: String) {
        voices.getOrPut(id) { loadVoice(id) }
    }

    /** 문장을 [SAMPLE_RATE] 표본의 소리로 바꾼다. [speed] 는 1.0 이 모델의 원래 빠르기다. 읽을 글자가 없으면 빈 배열이다. */
    fun synthesize(text: String, voiceId: String, speed: Float): FloatArray {
        val ids = encode(text)
        if (ids.isEmpty()) return FloatArray(0)
        prepareVoice(voiceId)
        val voice = voices.getValue(voiceId)
        val textLength = ids.size.toLong()
        return OnnxTensor.createTensor(
            environment,
            LongBuffer.wrap(ids),
            longArrayOf(1, textLength)
        ).use { textIds ->
            createMask(textLength).use { textMask ->
                val sampleCount = predictSampleCount(textIds, textMask, voice, speed)
                val latent = estimateLatent(textIds, textMask, voice, sampleCount)
                decode(latent, sampleCount).also { matchLoudness(it) }
            }
        }
    }

    /** 모델이 내는 소리는 작고 목소리마다 크기가 다르다. 가장 큰 표본을 [PEAK] 에 맞춘다. */
    private fun matchLoudness(samples: FloatArray) {
        val peak = samples.maxOfOrNull { abs(it) } ?: return
        if (peak == 0f) return
        for (i in samples.indices) samples[i] *= PEAK / peak
    }

    private fun predictSampleCount(
        textIds: OnnxTensor,
        textMask: OnnxTensor,
        voice: Voice,
        speed: Float
    ): Int = durationPredictor.run(
        mapOf("text_ids" to textIds, "style_dp" to voice.duration, "text_mask" to textMask)
    ).use { ((readFloats(it)[0] / speed + ENDING_SECONDS) * SAMPLE_RATE).toInt() }

    /** 잡음에서 시작해 문장과 목소리에 맞는 소리의 압축 표현을 [STEP_COUNT] 번에 걸쳐 만든다. */
    private fun estimateLatent(
        textIds: OnnxTensor,
        textMask: OnnxTensor,
        voice: Voice,
        sampleCount: Int
    ): FloatArray {
        val length = maxOf(1, (sampleCount + SAMPLES_PER_LATENT - 1) / SAMPLES_PER_LATENT)
        var latent =
            FloatArray(LATENT_CHANNELS * length) { random.nextGaussian().toFloat() * NOISE_SCALE }
        val encoderInputs =
            mapOf("text_ids" to textIds, "style_ttl" to voice.timbre, "text_mask" to textMask)
        textEncoder.run(encoderInputs).use { encoded ->
            createMask(length.toLong()).use { latentMask ->
                createScalar(STEP_COUNT).use { totalStep ->
                    val fixedInputs = mapOf(
                        "text_emb" to encoded.get(0) as OnnxTensor,
                        "style_ttl" to voice.timbre,
                        "latent_mask" to latentMask,
                        "text_mask" to textMask,
                        "total_step" to totalStep
                    )
                    repeat(STEP_COUNT) { step -> latent = refine(latent, length, step, fixedInputs) }
                }
            }
        }
        return latent
    }

    private fun refine(
        latent: FloatArray,
        length: Int,
        step: Int,
        fixedInputs: Map<String, OnnxTensor>
    ): FloatArray = createLatentTensor(latent, length).use { noisyLatent ->
        createScalar(step).use { currentStep ->
            vectorEstimator.run(
                fixedInputs + mapOf("noisy_latent" to noisyLatent, "current_step" to currentStep)
            ).use { readFloats(it) }
        }
    }

    private fun decode(latent: FloatArray, sampleCount: Int): FloatArray =
        createLatentTensor(latent, latent.size / LATENT_CHANNELS).use { tensor ->
            vocoder.run(mapOf("latent" to tensor)).use { result ->
                readFloats(result).let { it.copyOf(minOf(sampleCount, it.size)) }
            }
        }

    /** 한글을 자모로 풀어 모델의 글자 번호로 바꾼다. 모델이 모르는 글자는 뺀다. */
    private fun encode(text: String): LongArray {
        val cleaned = text.replace(Regex("\\s+"), " ").trim()
        if (cleaned.isEmpty()) return LongArray(0)
        val sentence = if (cleaned.last() in ".!?,") cleaned else "$cleaned."
        return "<ko>${Normalizer.normalize(sentence, Normalizer.Form.NFKD)}</ko>"
            .codePoints()
            .toArray()
            .filter { it < symbolIds.length() }
            .map { symbolIds.getLong(it) }
            .filter { it >= 0 }
            .toLongArray()
    }

    private fun loadVoice(id: String): Voice {
        val bytes = assets.open("$DIRECTORY/voices/$id.bin").use { it.readBytes() }
        val values = ByteBuffer.wrap(bytes).order(ByteOrder.LITTLE_ENDIAN).asFloatBuffer()
        val timbre = FloatArray(TIMBRE_ROWS * TIMBRE_COLUMNS).also { values.get(it) }
        val duration = FloatArray(DURATION_ROWS * DURATION_COLUMNS).also { values.get(it) }
        return Voice(
            createTensor(timbre, TIMBRE_ROWS, TIMBRE_COLUMNS),
            createTensor(duration, DURATION_ROWS, DURATION_COLUMNS)
        )
    }

    private fun openSession(name: String): OrtSession =
        assets.openFd("$DIRECTORY/$name.onnx").use { file ->
            FileInputStream(file.fileDescriptor).channel.use { channel ->
                val model =
                    channel.map(FileChannel.MapMode.READ_ONLY, file.startOffset, file.length)
                environment.createSession(model, options)
            }
        }

    private fun createTensor(values: FloatArray, rows: Int, columns: Int): OnnxTensor =
        OnnxTensor.createTensor(
            environment,
            FloatBuffer.wrap(values),
            longArrayOf(1, rows.toLong(), columns.toLong())
        )

    private fun createLatentTensor(latent: FloatArray, length: Int): OnnxTensor =
        createTensor(latent, LATENT_CHANNELS, length)

    private fun createMask(length: Long): OnnxTensor = OnnxTensor.createTensor(
        environment,
        FloatBuffer.wrap(FloatArray(length.toInt()) { 1f }),
        longArrayOf(1, 1, length)
    )

    private fun createScalar(value: Int): OnnxTensor =
        OnnxTensor.createTensor(environment, floatArrayOf(value.toFloat()))

    private fun readFloats(result: OrtSession.Result): FloatArray {
        val buffer = (result.get(0) as OnnxTensor).floatBuffer
        return FloatArray(buffer.remaining()).also { buffer.get(it) }
    }

    override fun close() {
        voices.values.forEach {
            it.timbre.close()
            it.duration.close()
        }
        listOf(durationPredictor, textEncoder, vectorEstimator, vocoder).forEach { it.close() }
        options.close()
    }

    companion object {
        const val SAMPLE_RATE = 44_100
        private const val DIRECTORY = "voice"
        private const val THREAD_COUNT = 4
        private const val STEP_COUNT = 8
        private const val PEAK = 0.8f

        // 모델이 짧은 문장의 길이를 모자라게 잡아 끝말("좌회전", "도착")을 삼킨다. 끝말이 들어갈 자리를 더 준다.
        private const val ENDING_SECONDS = 0.4f

        // 1.0 이면 가끔 음절을 삼킨다. Ko TTS 의 측정값(github.com/robbie-med/ko_tts)을 따른다.
        private const val NOISE_SCALE = 0.6f

        // 모델의 tts.json 값: base_chunk_size 512 × chunk_compress_factor 6, latent_dim 24 × 6.
        private const val SAMPLES_PER_LATENT = 3_072
        private const val LATENT_CHANNELS = 144
        private const val TIMBRE_ROWS = 50
        private const val TIMBRE_COLUMNS = 256
        private const val DURATION_ROWS = 8
        private const val DURATION_COLUMNS = 16

        /** 모델을 담지 않고 빌드한 앱에서는 거짓이다. */
        fun isInstalled(assets: AssetManager): Boolean =
            assets.list(DIRECTORY)?.contains("vocoder.onnx") == true
    }
}
