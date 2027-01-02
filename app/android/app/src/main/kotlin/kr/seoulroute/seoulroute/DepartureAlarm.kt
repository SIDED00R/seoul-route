package kr.seoulroute.seoulroute

import android.app.AlarmManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.Build

/**
 * 나갈 시각 알림 하나를 예약하고 띄운다. lib/departure/departure_alarm.dart 가 시각과 문구를 보낸다.
 * 폰이 꺼지면 AlarmManager 의 예약이 사라지므로 값을 저장해 두었다가 켜질 때 다시 예약한다.
 */
class DepartureAlarm(private val context: Context) {
    private val alarms = context.getSystemService(Context.ALARM_SERVICE) as AlarmManager
    private val notifications =
        context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
    private val saved = context.getSharedPreferences("departure_alarm", Context.MODE_PRIVATE)

    /** [ringAt] 에 알린다. [leaveAt] 이 지난 뒤에는 폰이 켜져도 다시 예약하지 않는다. 둘 다 epoch 밀리초다. */
    fun schedule(ringAt: Long, leaveAt: Long, title: String, text: String) {
        saved.edit()
            .putLong(RING_AT, ringAt)
            .putLong(LEAVE_AT, leaveAt)
            .putString(TITLE, title)
            .putString(TEXT, text)
            .apply()
        // 앞서 울려 떠 있는 알림을 누르면 새로 건 경로가 열리므로 지운다.
        notifications.cancel(NOTIFICATION_ID)
        arm(ringAt)
    }

    fun cancel() {
        alarms.cancel(ringIntent())
        saved.edit().clear().apply()
        notifications.cancel(NOTIFICATION_ID)
    }

    /** 폰이 꺼진 동안 울릴 시각이 지났으면 바로 울린다. */
    fun restore() {
        if (saved.getLong(LEAVE_AT, 0) > System.currentTimeMillis()) arm(saved.getLong(RING_AT, 0))
    }

    private fun arm(ringAt: Long) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.S || alarms.canScheduleExactAlarms()) {
            alarms.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, ringAt, ringIntent())
        } else {
            alarms.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, ringAt, ringIntent())
        }
    }

    private fun ringIntent(): PendingIntent = PendingIntent.getBroadcast(
        context,
        0,
        Intent(context, DepartureAlarmReceiver::class.java),
        PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
    )

    fun ring() {
        val title = saved.getString(TITLE, null) ?: return
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            notifications.createNotificationChannel(
                NotificationChannel(CHANNEL_ID, "나갈 시각", NotificationManager.IMPORTANCE_HIGH)
                    .apply { enableVibration(true) }
            )
        }
        val open = PendingIntent.getActivity(
            context,
            OPEN_REQUEST_CODE,
            Intent(context, MainActivity::class.java)
                .setAction(ACTION_OPEN)
                // 권한 창 같은 다른 화면이 위에 있어도 새로 쌓지 않고 떠 있는 MainActivity 로 보낸다.
                .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        val builder = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            // 앱이 저장본을 치우는 때(departure_alarm.dart 의 _keepAfterLeaving)에 알림도 사라진다.
            Notification.Builder(context, CHANNEL_ID).setTimeoutAfter(
                saved.getLong(LEAVE_AT, 0) + KEEP_AFTER_LEAVING_MILLISECONDS -
                    System.currentTimeMillis()
            )
        } else {
            @Suppress("DEPRECATION")
            Notification.Builder(context)
        }
        notifications.notify(
            NOTIFICATION_ID,
            builder
                .setSmallIcon(android.R.drawable.ic_menu_directions)
                .setContentTitle(title)
                .setContentText(saved.getString(TEXT, ""))
                .setCategory(Notification.CATEGORY_REMINDER)
                .setContentIntent(open)
                .setAutoCancel(true)
                .build()
        )
    }

    companion object {
        /** 알림을 눌러 여는 Intent 의 action. */
        const val ACTION_OPEN = "kr.seoulroute.seoulroute.OPEN_DEPARTURE"
        private const val CHANNEL_ID = "departure_alarm"
        private const val NOTIFICATION_ID = 7304
        private const val OPEN_REQUEST_CODE = 7305
        private const val KEEP_AFTER_LEAVING_MILLISECONDS = 30 * 60 * 1000L
        private const val RING_AT = "ring_at"
        private const val LEAVE_AT = "leave_at"
        private const val TITLE = "title"
        private const val TEXT = "text"
    }
}

/** 예약한 시각에 알림을 띄우고, 폰이 켜지면 예약을 되살린다. */
class DepartureAlarmReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val alarm = DepartureAlarm(context)
        if (intent.action == Intent.ACTION_BOOT_COMPLETED) alarm.restore() else alarm.ring()
    }
}
