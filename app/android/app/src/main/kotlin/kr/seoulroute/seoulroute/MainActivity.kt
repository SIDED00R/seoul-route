package kr.seoulroute.seoulroute

import android.Manifest
import android.content.ActivityNotFoundException
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.util.Log
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import kr.seoulroute.seoulroute.overlay.GuideOverlayController
import kr.seoulroute.seoulroute.voice.GuideAudioFocus
import kr.seoulroute.seoulroute.voice.GuideVoicePlayer
import kr.seoulroute.seoulroute.voice.SpeechSynthesizer

/** 앱의 플랫폼 채널(오디오 포커스, 안내 목소리, 안내 진행 알림, 뒤로 보내기, 미니 지도, 알림 권한, 나갈 시각 알림)을 등록하는 Activity. */
class MainActivity : FlutterActivity() {
    private var pendingNotification: MethodChannel.Result? = null
    private var pendingOverlayPermission: MethodChannel.Result? = null
    private lateinit var guideOverlay: GuideOverlayController
    private lateinit var audioFocus: GuideAudioFocus
    private lateinit var guideVoice: GuideVoicePlayer
    private var guideStatus: GuideStatusNotification? = null
    private var departureChannel: MethodChannel? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        // 시스템은 Activity 를 되살리거나 최근 앱에서 열 때도 처음 인텐트를 다시 준다. 그때는 알림을 누른 것이 아니다.
        val fromHistory = intent.flags and Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY != 0
        if (savedInstanceState != null || fromHistory) intent.action = null
        super.onCreate(savedInstanceState)
    }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        guideOverlay = GuideOverlayController(applicationContext)
        audioFocus = GuideAudioFocus(applicationContext)
        guideVoice = GuideVoicePlayer(applicationContext.assets)
        val messenger = flutterEngine.dartExecutor.binaryMessenger
        registerAudioFocusChannel(messenger)
        registerGuideVoiceChannel(messenger)
        registerStatusChannel(messenger)
        registerTaskChannel(messenger)
        registerOverlayChannel(messenger)
        registerNotificationPermissionChannel(messenger)
        registerDepartureAlarmChannel(messenger)
    }

    /** 안내 음성 동안 다른 앱 소리 줄이기(lib/guide/voice/audio_focus.dart). */
    private fun registerAudioFocusChannel(messenger: BinaryMessenger) {
        MethodChannel(messenger, AUDIO_FOCUS_CHANNEL).setMethodCallHandler { call, result ->
            when (call.method) {
                "duck" -> {
                    audioFocus.duck()
                    result.success(null)
                }

                "release" -> {
                    audioFocus.release()
                    result.success(null)
                }

                else -> result.notImplemented()
            }
        }
    }

    /** 앱에 담은 목소리로 읽기(lib/guide/voice/app_voice_speaker.dart). speak 는 다 읽었거나 멈춘 뒤에 답한다. */
    private fun registerGuideVoiceChannel(messenger: BinaryMessenger) {
        MethodChannel(messenger, GUIDE_VOICE_CHANNEL).setMethodCallHandler { call, result ->
            when (call.method) {
                "isInstalled" -> result.success(SpeechSynthesizer.isInstalled(assets))

                "prepare" -> guideVoice.prepare(
                    voiceId = call.argument<String>("voice") ?: "",
                    onDone = result::success
                )

                "speak" -> guideVoice.speak(
                    text = call.argument<String>("text") ?: "",
                    voiceId = call.argument<String>("voice") ?: "",
                    speed = (call.argument<Double>("speed") ?: 1.0).toFloat(),
                    pitch = (call.argument<Double>("pitch") ?: 1.0).toFloat(),
                    onDone = result::success
                )

                "stop" -> {
                    guideVoice.stop()
                    result.success(null)
                }

                "unload" -> {
                    guideVoice.unload()
                    result.success(null)
                }

                else -> result.notImplemented()
            }
        }
    }

    /**
     * 안내 진행 알림(lib/guide/status_notification.dart). 안내가 끝나면 앱이 cancel 을 부르고, Activity 가 파괴되면
     * onDestroy 가 지운다.
     */
    private fun registerStatusChannel(messenger: BinaryMessenger) {
        val status = GuideStatusNotification(applicationContext)
        guideStatus = status
        MethodChannel(messenger, STATUS_CHANNEL).setMethodCallHandler { call, result ->
            when (call.method) {
                "show" -> {
                    status.show(
                        call.argument<String>("title") ?: "",
                        call.argument<String>("text") ?: ""
                    )
                    result.success(null)
                }

                "cancel" -> {
                    status.cancel()
                    result.success(null)
                }

                else -> result.notImplemented()
            }
        }
    }

    /** 안내 중 뒤로가기(lib/application_task.dart). 뒤로 보내기만 한다. */
    private fun registerTaskChannel(messenger: BinaryMessenger) {
        MethodChannel(messenger, TASK_CHANNEL).setMethodCallHandler { call, result ->
            when (call.method) {
                "moveToBack" -> result.success(moveTaskToBack(true))
                else -> result.notImplemented()
            }
        }
    }

    private fun registerOverlayChannel(messenger: BinaryMessenger) {
        val overlayChannel = MethodChannel(messenger, OVERLAY_CHANNEL)
        guideOverlay.onOpacityCommitted =
            { value -> overlayChannel.invokeMethod("opacityChanged", value.toDouble()) }
        overlayChannel.setMethodCallHandler { call, result ->
            when (call.method) {
                "requestPermission" -> requestOverlayPermission(result)

                "setEnabled" -> {
                    val enabled = call.argument<Boolean>("enabled") == true
                    call.argument<Double>("opacity")?.let {
                        guideOverlay.setOpacity(it.toFloat())
                    }
                    guideOverlay.setEnabled(enabled)
                    result.success(null)
                }

                "setOpacity" -> setOverlayOpacity(call, result)

                "update" -> updateOverlay(call, result)

                else -> result.notImplemented()
            }
        }
    }

    private fun setOverlayOpacity(call: MethodCall, result: MethodChannel.Result) {
        val opacity = call.argument<Double>("opacity")
        if (opacity == null) {
            result.error("bad_args", "opacity 가 없습니다", null)
        } else {
            guideOverlay.setOpacity(opacity.toFloat())
            result.success(null)
        }
    }

    private fun updateOverlay(call: MethodCall, result: MethodChannel.Result) {
        @Suppress("UNCHECKED_CAST")
        val data = call.arguments as? Map<String, Any?>
        if (data == null) {
            result.error("bad_args", "오버레이 데이터가 없습니다", null)
        } else {
            guideOverlay.update(data)
            result.success(null)
        }
    }

    /**
     * 알림창에 알림을 띄우는 POST_NOTIFICATIONS 권한 요청(lib/guide/status_notification.dart).
     * Android 13(API 33) 미만은 이 런타임 권한이 없어 바로 true 를 돌려준다.
     */
    private fun registerNotificationPermissionChannel(messenger: BinaryMessenger) {
        val channel = MethodChannel(messenger, NOTIFICATION_PERMISSION_CHANNEL)
        channel.setMethodCallHandler { call, result ->
            when {
                call.method != "request" -> result.notImplemented()

                Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
                    checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) ==
                    PackageManager.PERMISSION_GRANTED ->
                    result.success(true)

                pendingNotification != null -> result.success(false)

                else -> {
                    pendingNotification = result
                    requestPermissions(
                        arrayOf(Manifest.permission.POST_NOTIFICATIONS),
                        NOTIFICATION_REQUEST_CODE
                    )
                }
            }
        }
    }

    /**
     * 나갈 시각 알림(lib/departure/departure_alarm.dart). onNewIntent 로 온 누름은 opened 로 알리고, 처음 인텐트로 온
     * 누름은 앱이 takeOpened 로 묻는다.
     */
    private fun registerDepartureAlarmChannel(messenger: BinaryMessenger) {
        val alarm = DepartureAlarm(applicationContext)
        val channel = MethodChannel(messenger, DEPARTURE_ALARM_CHANNEL)
        departureChannel = channel
        channel.setMethodCallHandler { call, result ->
            when (call.method) {
                "schedule" -> {
                    alarm.schedule(
                        ringAt = call.argument<Long>("ring_at") ?: 0,
                        leaveAt = call.argument<Long>("leave_at") ?: 0,
                        title = call.argument<String>("title") ?: "",
                        text = call.argument<String>("text") ?: ""
                    )
                    result.success(null)
                }

                "cancel" -> {
                    alarm.cancel()
                    result.success(null)
                }

                "takeOpened" -> {
                    result.success(intent.action == DepartureAlarm.ACTION_OPEN)
                    intent.action = null
                }

                else -> result.notImplemented()
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        if (intent.action == DepartureAlarm.ACTION_OPEN) {
            departureChannel?.invokeMethod("opened", null)
        }
    }

    override fun onRequestPermissionsResult(
        requestCode: Int,
        permissions: Array<String>,
        grantResults: IntArray
    ) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode != NOTIFICATION_REQUEST_CODE) return
        pendingNotification?.success(
            grantResults.firstOrNull() == PackageManager.PERMISSION_GRANTED
        )
        pendingNotification = null
    }

    private fun requestOverlayPermission(result: MethodChannel.Result) {
        if (Settings.canDrawOverlays(this)) {
            result.success(true)
            return
        }
        if (pendingOverlayPermission != null) {
            result.success(false)
            return
        }
        try {
            startActivityForResult(
                Intent(
                    Settings.ACTION_MANAGE_OVERLAY_PERMISSION,
                    Uri.parse("package:$packageName")
                ),
                OVERLAY_REQUEST_CODE
            )
        } catch (e: ActivityNotFoundException) {
            Log.w(TAG, "overlay permission settings unavailable", e)
            result.success(false)
            return
        }
        pendingOverlayPermission = result
    }

    @Deprecated("Deprecated in Android")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != OVERLAY_REQUEST_CODE) return
        pendingOverlayPermission?.success(Settings.canDrawOverlays(this))
        pendingOverlayPermission = null
    }

    override fun onUserLeaveHint() {
        super.onUserLeaveHint()
        if (::guideOverlay.isInitialized) guideOverlay.onApplicationBackgrounded()
    }

    override fun onResume() {
        super.onResume()
        // 일부 제조사 설정 화면은 onActivityResult 를 보내지 않는다. 앱으로 돌아온 시점에도 권한 요청을 끝낸다.
        pendingOverlayPermission?.success(Settings.canDrawOverlays(this))
        pendingOverlayPermission = null
        if (::guideOverlay.isInitialized) guideOverlay.onApplicationForegrounded()
    }

    override fun onDestroy() {
        // isFinishing 이 아닌 파괴("활동 보존 안 함"·백그라운드 회수)에서도 정리한다. 이 Activity 의 Flutter 엔진(안내 세션)이
        // 같이 죽어 창을 갱신할 주체가 없다.
        if (::guideOverlay.isInitialized) guideOverlay.stop()
        if (::audioFocus.isInitialized) audioFocus.release()
        if (::guideVoice.isInitialized) guideVoice.release()
        guideStatus?.cancel()
        super.onDestroy()
    }

    companion object {
        private const val TAG = "MainActivity"
        private const val NOTIFICATION_PERMISSION_CHANNEL = "seoul_route/notification_permission"
        private const val STATUS_CHANNEL = "seoul_route/guide_status"
        private const val TASK_CHANNEL = "seoul_route/app_task"
        private const val OVERLAY_CHANNEL = "seoul_route/guide_overlay"
        private const val AUDIO_FOCUS_CHANNEL = "seoul_route/audio_focus"
        private const val GUIDE_VOICE_CHANNEL = "seoul_route/guide_voice"
        private const val DEPARTURE_ALARM_CHANNEL = "seoul_route/departure_alarm"
        private const val NOTIFICATION_REQUEST_CODE = 7301
        private const val OVERLAY_REQUEST_CODE = 7303
    }
}
