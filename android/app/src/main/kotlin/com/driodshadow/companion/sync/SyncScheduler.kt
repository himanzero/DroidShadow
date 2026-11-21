package com.driodshadow.companion.sync

import android.content.Context
import androidx.work.Constraints
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.NetworkType
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import java.util.concurrent.TimeUnit

/**
 * Configures or cancels the WorkManager periodic personal-data background sync.
 */
object SyncScheduler {

    private const val UNIQUE_WORK_NAME = "driodshadow_bg_sync"

    fun applySchedule(
        context: Context,
        enabled: Boolean,
        intervalHours: Long,
        requireCharging: Boolean,
    ) {
        val wm = WorkManager.getInstance(context.applicationContext)
        if (!enabled) {
            wm.cancelUniqueWork(UNIQUE_WORK_NAME)
            return
        }

        val safeHours = intervalHours.coerceAtLeast(1L)
        val constraints = Constraints.Builder()
            .setRequiredNetworkType(NetworkType.UNMETERED)
            .setRequiresCharging(requireCharging)
            .build()

        val req = PeriodicWorkRequestBuilder<BackgroundSyncWorker>(safeHours, TimeUnit.HOURS)
            .setConstraints(constraints)
            .build()

        wm.enqueueUniquePeriodicWork(
            UNIQUE_WORK_NAME,
            ExistingPeriodicWorkPolicy.UPDATE,
            req,
        )
    }
}
