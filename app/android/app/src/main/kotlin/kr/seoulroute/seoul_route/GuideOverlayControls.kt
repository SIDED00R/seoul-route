package kr.seoulroute.seoul_route

import android.content.Context
import android.content.res.ColorStateList
import android.graphics.Color
import android.graphics.PixelFormat
import android.graphics.drawable.GradientDrawable
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.util.Log
import android.util.TypedValue
import android.view.Gravity
import android.view.MotionEvent
import android.view.View
import android.view.WindowManager
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.SeekBar
import android.widget.TextView
import kotlin.math.roundToInt

/**
 * 미니 지도(터치 통과 창) 위의 손잡이(⚙)와, 탭하면 손잡이 높이에 펼쳐지는 진하기 슬라이더 띠.
 * 미니 지도 창은 터치를 못 받으므로 이 작은 창이 대신 입력을 받는다 — 손잡이 32dp(펼치면 띠 56dp 한 줄) 밖은
 * FLAG_NOT_TOUCH_MODAL 로 뒤 앱에 그대로 간다. 끄는 동안 [onPreview] 로 미니 지도에 바로 반영하고, 손을 떼면
 * [onCommit] 으로 설정에 저장한다. 바깥을 누르거나(FLAG_WATCH_OUTSIDE_TOUCH) 4초 동안 입력이 없으면 손잡이로 접힌다.
 * 손잡이는 처음엔 오른쪽 위에 뜨고, 길게 눌러 끌면 옮겨지며 놓은 자리를 [GuideOverlayHandleStore] 에 저장한다.
 */
class GuideOverlayControls(
    private val appContext: Context,
    private val onPreview: (Float) -> Unit,
    private val onCommit: (Float) -> Unit
) {
    private var windowManager: WindowManager? = null
    private var root: View? = null
    private var label: TextView? = null
    private var expanded = false
    private var opacity = 0.5f
    private val handler = Handler(Looper.getMainLooper())
    private val collapse = Runnable { if (expanded) show(expanded = false) }
    private val store = GuideOverlayHandleStore(appContext)
    private var handleAt: HandleOffset? = null // 이번 실행에서 정한 손잡이 위치(px). 없으면 저장값·기본값
    private var drag: GuideOverlayHandleDrag? = null
    private var dragStart = HandleOffset(0, 0)

    /** 손잡이 상태로 띄운다(미니 지도가 뜰 때). */
    fun show(opacity: Float) {
        this.opacity = opacity
        show(expanded = false)
    }

    /** 앱 쪽에서 값이 바뀌었을 때 띠의 표시만 맞춘다. */
    fun setOpacity(value: Float) {
        opacity = value
        label?.text = percent(value)
    }

    fun hide() {
        handler.removeCallbacks(collapse)
        drag?.release()
        drag = null
        root?.let { view ->
            try {
                windowManager?.removeView(view)
            } catch (_: IllegalArgumentException) {
                // 시스템이 이미 창을 제거했다.
            }
        }
        root = null
        label = null
        windowManager = null
        expanded = false
    }

    private fun show(expanded: Boolean) {
        val wm = windowManager
            ?: (appContext.getSystemService(Context.WINDOW_SERVICE) as WindowManager).also {
                windowManager = it
            }
        root?.let { old ->
            try {
                wm.removeView(old)
            } catch (_: IllegalArgumentException) {
                // 이미 제거됨
            }
        }
        root = null
        label = null
        drag?.release()
        drag = null
        this.expanded = expanded
        val view = if (expanded) buildStrip() else buildHandle()
        try {
            wm.addView(view, params(expanded))
            root = view
        } catch (e: WindowManager.BadTokenException) {
            Log.w(TAG, "controls window rejected", e)
        } catch (e: SecurityException) {
            Log.w(TAG, "controls window permission rejected", e)
        }
        handler.removeCallbacks(collapse)
        if (expanded) handler.postDelayed(collapse, COLLAPSE_MS)
    }

    private fun params(expanded: Boolean): WindowManager.LayoutParams {
        val height = dp(if (expanded) STRIP_DP else HANDLE_DP)
        val width = if (expanded) WindowManager.LayoutParams.MATCH_PARENT else dp(HANDLE_DP)
        return WindowManager.LayoutParams(
            width,
            height,
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY
            } else {
                @Suppress("DEPRECATION")
                WindowManager.LayoutParams.TYPE_PHONE
            },
            WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or
                WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL or
                WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN or
                WindowManager.LayoutParams.FLAG_WATCH_OUTSIDE_TOUCH,
            PixelFormat.TRANSLUCENT
        ).apply {
            gravity = Gravity.TOP or Gravity.END
            val at = handleOffset()
            x = if (expanded) 0 else at.right
            y = if (expanded) {
                HandlePlacement.stripTop(
                    at.top,
                    dp(STRIP_DP),
                    screenHeightPx(),
                    statusBarHeightPx()
                )
            } else {
                at.top
            }
        }
    }

    /** 손잡이 위치(px): 이번에 끈 자리 > 저장된 자리 > 오른쪽 위(상태 표시줄 아래) 순, 지금 화면 안으로 자른다. */
    private fun handleOffset(): HandleOffset {
        val default = HandleOffset(dp(MARGIN_DP), statusBarHeightPx() + dp(MARGIN_DP))
        val at = handleAt ?: store.load() ?: default
        val width = appContext.resources.displayMetrics.widthPixels
        return HandlePlacement.clamp(
            at,
            width,
            screenHeightPx(),
            dp(HANDLE_DP),
            statusBarHeightPx()
        )
    }

    /** 손잡이·띠가 내려갈 수 있는 아래 끝 = 화면 높이 − 내비게이션 바. 그 아래(제스처 막대 영역)를 가로로 밀면 앱 전환
     *  제스처가 된다. */
    private fun screenHeightPx(): Int {
        val res = appContext.resources
        val id = res.getIdentifier("navigation_bar_height", "dimen", "android")
        val nav = if (id > 0) res.getDimensionPixelSize(id) else 0
        return res.displayMetrics.heightPixels - nav
    }

    private fun moveHandle(to: HandleOffset) {
        val view = root ?: return
        val wm = windowManager ?: return
        val params = view.layoutParams as? WindowManager.LayoutParams ?: return
        handleAt = to
        val at = handleOffset()
        params.x = at.right
        params.y = at.top
        try {
            wm.updateViewLayout(view, params)
        } catch (_: IllegalArgumentException) {
            // 창이 이미 제거됐다.
        }
    }

    /** 미니 지도 창은 화면 맨 위(LAYOUT_IN_SCREEN)부터라 상태 표시줄 높이만큼 내려야 손잡이가 시계·아이콘과 안 겹친다. */
    private fun statusBarHeightPx(): Int {
        val id = appContext.resources.getIdentifier("status_bar_height", "dimen", "android")
        return if (id > 0) appContext.resources.getDimensionPixelSize(id) else dp(24)
    }

    private fun buildHandle(): View {
        val icon = ImageView(appContext).apply {
            setImageResource(android.R.drawable.ic_menu_preferences)
            imageTintList = ColorStateList.valueOf(Color.WHITE)
            val pad = dp(6)
            setPadding(pad, pad, pad, pad)
        }
        val bg = GradientDrawable().apply {
            shape = GradientDrawable.OVAL
            setColor(HANDLE_COLOR)
        }
        return FrameLayout(appContext).apply {
            background = bg
            contentDescription = "미니 지도 진하기(길게 눌러 옮기기)"
            addView(
                icon,
                FrameLayout.LayoutParams(
                    FrameLayout.LayoutParams.MATCH_PARENT,
                    FrameLayout.LayoutParams.MATCH_PARENT
                )
            )
            setOnClickListener { show(expanded = true) }
            val listener = GuideOverlayHandleDrag(
                this,
                onDragStart = {
                    dragStart = handleOffset()
                    bg.setColor(HANDLE_DRAG_COLOR)
                },
                onDrag = { dx, dy -> moveHandle(HandlePlacement.dragged(dragStart, dx, dy)) },
                onDrop = {
                    bg.setColor(HANDLE_COLOR)
                    store.save(handleOffset())
                }
            )
            drag = listener
            setOnTouchListener(listener)
        }
    }

    private fun buildStrip(): View {
        val title = TextView(appContext).apply {
            text = "진하기"
            setTextColor(Color.WHITE)
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 13f)
        }
        val value = TextView(appContext).apply {
            text = percent(opacity)
            setTextColor(Color.WHITE)
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 13f)
            minWidth = dp(44)
            gravity = Gravity.END
        }
        label = value
        val seek = SeekBar(appContext).apply {
            max = MAX_PERCENT - MIN_PERCENT
            progress = percentOf(opacity) - MIN_PERCENT
            progressTintList = ColorStateList.valueOf(Color.WHITE)
            thumbTintList = ColorStateList.valueOf(Color.WHITE)
            setOnSeekBarChangeListener(object : SeekBar.OnSeekBarChangeListener {
                override fun onProgressChanged(bar: SeekBar, progress: Int, fromUser: Boolean) {
                    if (!fromUser) return
                    opacity = (progress + MIN_PERCENT) / 100f * MAX_ALPHA
                    value.text = percent(opacity)
                    onPreview(opacity)
                    restartCollapse()
                }

                override fun onStartTrackingTouch(bar: SeekBar) {
                    handler.removeCallbacks(collapse)
                }

                override fun onStopTrackingTouch(bar: SeekBar) {
                    onCommit(opacity)
                    restartCollapse()
                }
            })
        }
        return LinearLayout(appContext).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            background = GradientDrawable().apply {
                cornerRadius = dp(12).toFloat()
                setColor(0xE6000000.toInt()) // 아래 안내 문구가 비쳐 보이지 않게 거의 불투명
            }
            setPadding(dp(12), dp(4), dp(12), dp(4))
            addView(title)
            addView(
                seek,
                LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f).apply {
                    marginStart = dp(8)
                    marginEnd = dp(8)
                }
            )
            addView(value)
            // 띠 밖을 누르면 접는다. 이벤트를 소비하지 않아 뒤 앱의 터치는 그대로 간다.
            setOnTouchListener { _, event ->
                if (event.action == MotionEvent.ACTION_OUTSIDE) show(expanded = false)
                false
            }
        }
    }

    private fun restartCollapse() {
        handler.removeCallbacks(collapse)
        handler.postDelayed(collapse, COLLAPSE_MS)
    }

    /** 알파 → 화면 퍼센트. 100% = MAX_ALPHA(Settings.overlayPercentOf 와 같은 식). */
    private fun percentOf(alpha: Float): Int = (alpha / MAX_ALPHA * 100).roundToInt()

    private fun percent(value: Float): String = "${percentOf(value)}%"

    private fun dp(value: Int): Int = (value * appContext.resources.displayMetrics.density).toInt()

    companion object {
        private const val TAG = "GuideOverlayControls"
        private const val HANDLE_DP = 32 // 손잡이 지름. 뒤 앱을 가리는(터치를 가로채는) 영역도 이만큼뿐이다
        private const val STRIP_DP = 56
        private const val MARGIN_DP = 8
        private const val COLLAPSE_MS = 4000L
        private const val HANDLE_COLOR = 0xB3000000.toInt()
        private const val HANDLE_DRAG_COLOR = 0xE61E88E5.toInt() // 끄는 중임을 알리는 파란색

        // 화면은 5~100%, 알파는 퍼센트 × MAX_ALPHA(앱 Settings.overlayAlphaOf 와 같은 식). 0.8 은 Android 터치 차단 상한.
        private const val MIN_PERCENT = 5
        private const val MAX_PERCENT = 100
        private const val MAX_ALPHA = 0.8f
    }
}
