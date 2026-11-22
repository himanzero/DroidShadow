package com.driodshadow.companion

import android.content.Context
import android.content.res.Configuration
import java.util.Locale

/**
 * Wraps a base [Context] with the user-selected in-app locale persisted in `driodshadow_prefs`.
 */
object LocaleHelper {
    private const val PREFS_NAME = "driodshadow_prefs"
    private const val KEY_LOCALE_TAG = "app_locale_tag"

    fun wrap(base: Context): Context {
        val prefs = base.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        val tag = prefs.getString(KEY_LOCALE_TAG, "").orEmpty().trim()
        if (tag.isEmpty()) return base
        val locale = Locale.forLanguageTag(tag)
        Locale.setDefault(locale)
        val cfg = Configuration(base.resources.configuration)
        cfg.setLocale(locale)
        return base.createConfigurationContext(cfg)
    }
}
