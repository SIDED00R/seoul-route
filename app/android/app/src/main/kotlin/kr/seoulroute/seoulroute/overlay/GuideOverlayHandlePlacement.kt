package kr.seoulroute.seoulroute.overlay

import android.content.Context
import kotlin.math.roundToInt

/**
 * 진하기 손잡이 위치. 손잡이 창이 Gravity.TOP|END 라 rightPixels 는 화면 오른쪽 끝에서, topPixels 는 화면 위에서 잰
 * 거리이고 WindowManager.LayoutParams 의 x·y 와 같다.
 */
data class HandleOffset(val rightPixels: Int, val topPixels: Int)

/** 손잡이·띠 위치 계산. */
object HandlePlacement {
    /** 지름 sizePixels 손잡이가 화면 안이고 minTopPixels(상태 표시줄 아래) 이상에 있도록 자른다. */
    fun clamp(
        offset: HandleOffset,
        widthPixels: Int,
        heightPixels: Int,
        sizePixels: Int,
        minTopPixels: Int
    ): HandleOffset = HandleOffset(
        offset.rightPixels.coerceIn(0, maxOf(0, widthPixels - sizePixels)),
        offset.topPixels.coerceIn(minTopPixels, maxOf(minTopPixels, heightPixels - sizePixels))
    )

    /** 끌기 시작 위치 start 에서 손가락이 움직였을 때. rightPixels 는 오른쪽 끝 기준이라 손가락과 반대로 간다. */
    fun applyDrag(start: HandleOffset, deltaXPixels: Int, deltaYPixels: Int): HandleOffset =
        HandleOffset(start.rightPixels - deltaXPixels, start.topPixels + deltaYPixels)

    /** 펼친 띠의 위쪽 자리. 손잡이 높이에 맞추되 화면 아래로 넘치지 않게 한다. */
    fun calculateStripTopPixels(
        handleTopPixels: Int,
        stripHeightPixels: Int,
        heightPixels: Int,
        minTopPixels: Int
    ): Int = handleTopPixels.coerceIn(
        minTopPixels,
        maxOf(minTopPixels, heightPixels - stripHeightPixels)
    )
}

/** 사용자가 끌어 놓은 손잡이 위치를 dp 로 저장한다(화면 밀도가 바뀌어도 같은 자리). 앱 설정과 따로 둔다. */
class GuideOverlayHandleStore(context: Context) {
    private val preferences = context.getSharedPreferences(PREFERENCES_NAME, Context.MODE_PRIVATE)
    private val density = context.resources.displayMetrics.density

    /** 저장된 위치. 끌어 본 적이 없으면 null. */
    fun load(): HandleOffset? {
        if (!preferences.contains(KEY_RIGHT_DP) || !preferences.contains(KEY_TOP_DP)) return null
        return HandleOffset(
            (preferences.getFloat(KEY_RIGHT_DP, 0f) * density).roundToInt(),
            (preferences.getFloat(KEY_TOP_DP, 0f) * density).roundToInt()
        )
    }

    fun save(offset: HandleOffset) {
        preferences.edit()
            .putFloat(KEY_RIGHT_DP, offset.rightPixels / density)
            .putFloat(KEY_TOP_DP, offset.topPixels / density)
            .apply()
    }

    companion object {
        private const val PREFERENCES_NAME = "guide_overlay_handle"
        private const val KEY_RIGHT_DP = "right_dp"
        private const val KEY_TOP_DP = "top_dp"
    }
}
