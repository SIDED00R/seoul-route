package kr.seoulroute.seoulroute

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
    private val applicationContext: Context,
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
    private val store = GuideOverlayHandleStore(applicationContext)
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
        label?.text = formatPercent(value)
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
        val manager = windowManager
            ?: (applicationContext.getSystemService(Context.WINDOW_SERVICE) as WindowManager)
                .also { windowManager = it }
        root?.let { old ->
            try {
                manager.removeView(old)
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
            manager.addView(view, buildLayoutParams(expanded))
            root = view
        } catch (e: WindowManager.BadTokenException) {
            Log.w(TAG, "controls window rejected", e)
        } catch (e: SecurityException) {
            Log.w(TAG, "controls window permission rejected", e)
        }
        handler.removeCallbacks(collapse)
        if (expanded) handler.postDelayed(collapse, COLLAPSE_DELAY_MILLISECONDS)
    }

    private fun buildLayoutParams(expanded: Boolean): WindowManager.LayoutParams {
        val height = convertDpToPixels(if (expanded) STRIP_DP else HANDLE_DP)
        val width = if (expanded) {
            WindowManager.LayoutParams.MATCH_PARENT
        } else {
            convertDpToPixels(HANDLE_DP)
        }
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
            val offset = resolveHandleOffset()
            x = if (expanded) 0 else offset.right
            y = if (expanded) {
                HandlePlacement.calculateStripTop(
                    offset.top,
                    convertDpToPixels(STRIP_DP),
                    measureScreenHeightPixels(),
                    measureStatusBarHeightPixels()
                )
            } else {
                offset.top
            }
        }
    }

    /** 손잡이 위치(px): 이번에 끈 자리 > 저장된 자리 > 오른쪽 위(상태 표시줄 아래) 순, 지금 화면 안으로 자른다. */
    private fun resolveHandleOffset(): HandleOffset {
        val margin = convertDpToPixels(MARGIN_DP)
        val default = HandleOffset(margin, measureStatusBarHeightPixels() + margin)
        val offset = handleAt ?: store.load() ?: default
        val width = applicationContext.resources.displayMetrics.widthPixels
        return HandlePlacement.clamp(
            offset,
            width,
            measureScreenHeightPixels(),
            convertDpToPixels(HANDLE_DP),
            measureStatusBarHeightPixels()
        )
    }

    /** 손잡이·띠가 내려갈 수 있는 아래 끝 = 화면 높이 − 내비게이션 바. 그 아래(제스처 막대 영역)를 가로로 밀면 앱 전환
     *  제스처가 된다. */
    private fun measureScreenHeightPixels(): Int {
        val resources = applicationContext.resources
        val id = resources.getIdentifier("navigation_bar_height", "dimen", "android")
        val navigationBarHeight = if (id > 0) resources.getDimensionPixelSize(id) else 0
        return resources.displayMetrics.heightPixels - navigationBarHeight
    }

    private fun moveHandle(to: HandleOffset) {
        val view = root ?: return
        val manager = windowManager ?: return
        val layoutParams = view.layoutParams as? WindowManager.LayoutParams ?: return
        handleAt = to
        val offset = resolveHandleOffset()
        layoutParams.x = offset.right
        layoutParams.y = offset.top
        try {
            manager.updateViewLayout(view, layoutParams)
        } catch (_: IllegalArgumentException) {
            // 창이 이미 제거됐다.
        }
    }

    /** 미니 지도 창은 화면 맨 위(LAYOUT_IN_SCREEN)부터라 상태 표시줄 높이만큼 내려야 손잡이가 시계·아이콘과 안 겹친다. */
    private fun measureStatusBarHeightPixels(): Int {
        val resources = applicationContext.resources
        val id = resources.getIdentifier("status_bar_height", "dimen", "android")
        return if (id > 0) resources.getDimensionPixelSize(id) else convertDpToPixels(24)
    }

    private fun buildHandle(): View {
        val icon = ImageView(applicationContext).apply {
            setImageResource(android.R.drawable.ic_menu_preferences)
            imageTintList = ColorStateList.valueOf(Color.WHITE)
            val padding = convertDpToPixels(6)
            setPadding(padding, padding, padding, padding)
        }
        val handleBackground = GradientDrawable().apply {
            shape = GradientDrawable.OVAL
            setColor(HANDLE_COLOR)
        }
        return FrameLayout(applicationContext).apply {
            background = handleBackground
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
                    dragStart = resolveHandleOffset()
                    handleBackground.setColor(HANDLE_DRAG_COLOR)
                },
                onDrag = { deltaX, deltaY ->
                    moveHandle(HandlePlacement.applyDrag(dragStart, deltaX, deltaY))
                },
                onDrop = {
                    handleBackground.setColor(HANDLE_COLOR)
                    store.save(resolveHandleOffset())
                }
            )
            drag = listener
            setOnTouchListener(listener)
        }
    }

    private fun buildStrip(): View {
        val title = TextView(applicationContext).apply {
            text = "진하기"
            setTextColor(Color.WHITE)
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 13f)
        }
        val value = TextView(applicationContext).apply {
            text = formatPercent(opacity)
            setTextColor(Color.WHITE)
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 13f)
            minWidth = convertDpToPixels(44)
            gravity = Gravity.END
        }
        label = value
        val horizontalPadding = convertDpToPixels(12)
        val verticalPadding = convertDpToPixels(4)
        return LinearLayout(applicationContext).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            background = GradientDrawable().apply {
                cornerRadius = convertDpToPixels(12).toFloat()
                setColor(0xE6000000.toInt()) // 아래 안내 문구가 비쳐 보이지 않게 거의 불투명
            }
            setPadding(horizontalPadding, verticalPadding, horizontalPadding, verticalPadding)
            addView(title)
            addView(
                buildSeekBar(value),
                LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f).apply {
                    marginStart = convertDpToPixels(8)
                    marginEnd = convertDpToPixels(8)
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

    private fun buildSeekBar(valueLabel: TextView): SeekBar = SeekBar(applicationContext).apply {
        max = MAX_PERCENT - MIN_PERCENT
        progress = toPercent(opacity) - MIN_PERCENT
        progressTintList = ColorStateList.valueOf(Color.WHITE)
        thumbTintList = ColorStateList.valueOf(Color.WHITE)
        setOnSeekBarChangeListener(object : SeekBar.OnSeekBarChangeListener {
            override fun onProgressChanged(seekBar: SeekBar, progress: Int, fromUser: Boolean) {
                if (!fromUser) return
                opacity = (progress + MIN_PERCENT) / 100f * MAX_ALPHA
                valueLabel.text = formatPercent(opacity)
                onPreview(opacity)
                restartCollapse()
            }

            override fun onStartTrackingTouch(seekBar: SeekBar) {
                handler.removeCallbacks(collapse)
            }

            override fun onStopTrackingTouch(seekBar: SeekBar) {
                onCommit(opacity)
                restartCollapse()
            }
        })
    }

    private fun restartCollapse() {
        handler.removeCallbacks(collapse)
        handler.postDelayed(collapse, COLLAPSE_DELAY_MILLISECONDS)
    }

    /** 알파 → 화면 퍼센트. 100% = MAX_ALPHA(Settings.overlayPercentOf 와 같은 식). */
    private fun toPercent(alpha: Float): Int = (alpha / MAX_ALPHA * 100).roundToInt()

    private fun formatPercent(value: Float): String = "${toPercent(value)}%"

    private fun convertDpToPixels(value: Int): Int =
        (value * applicationContext.resources.displayMetrics.density).toInt()

    companion object {
        private const val TAG = "GuideOverlayControls"
        private const val HANDLE_DP = 32 // 손잡이 지름. 뒤 앱을 가리는(터치를 가로채는) 영역도 이만큼뿐이다
        private const val STRIP_DP = 56
        private const val MARGIN_DP = 8
        private const val COLLAPSE_DELAY_MILLISECONDS = 4000L
        private const val HANDLE_COLOR = 0xB3000000.toInt()
        private const val HANDLE_DRAG_COLOR = 0xE61E88E5.toInt() // 끄는 중임을 알리는 파란색

        // 화면은 5~100%, 알파는 퍼센트 × MAX_ALPHA(앱 Settings.overlayAlphaOf 와 같은 식). 0.8 은 Android 터치 차단 상한.
        private const val MIN_PERCENT = 5
        private const val MAX_PERCENT = 100
        private const val MAX_ALPHA = 0.8f
    }
}
