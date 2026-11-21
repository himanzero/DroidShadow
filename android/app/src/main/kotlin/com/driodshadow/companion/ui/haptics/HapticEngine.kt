package com.driodshadow.companion.ui.haptics

import android.os.Build
import android.os.SystemClock
import android.view.HapticFeedbackConstants
import android.view.View

/**
 * Semantic haptic feedback channels following DriodShadow's Quiet Luxury UI guidelines.
 */
class HapticEngine(private val view: View) {
    private var lastTriggerMs = 0L

    fun tap() {
        perform(HapticFeedbackConstants.KEYBOARD_TAP)
    }

    fun snap() {
        val code = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            HapticFeedbackConstants.SEGMENT_TICK
        } else {
            HapticFeedbackConstants.CLOCK_TICK
        }
        perform(code)
    }

    fun toggle() {
        val code = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            HapticFeedbackConstants.CONFIRM
        } else {
            HapticFeedbackConstants.CONTEXT_CLICK
        }
        perform(code)
    }

    fun success() {
        val code = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            HapticFeedbackConstants.CONFIRM
        } else {
            HapticFeedbackConstants.LONG_PRESS
        }
        perform(code, bypassCooldown = true)
        view.postDelayed({ view.performHapticFeedback(HapticFeedbackConstants.CLOCK_TICK) }, 110L)
    }

    private fun perform(constant: Int, bypassCooldown: Boolean = false) {
        val now = SystemClock.elapsedRealtime()
        if (!bypassCooldown && now - lastTriggerMs < 45L) {
            return
        }
        lastTriggerMs = now
        view.performHapticFeedback(constant)
    }
}
