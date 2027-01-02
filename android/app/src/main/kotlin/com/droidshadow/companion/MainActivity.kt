package com.droidshadow.companion

import android.Manifest
import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.FilterChip
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Tab
import androidx.compose.material3.TabRow
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import com.droidshadow.companion.data.FileBackupScanner
import com.droidshadow.companion.model.DatasetKind
import com.droidshadow.companion.net.PendingHardwareIdentityConfirmation
import com.droidshadow.companion.sms.DefaultSmsHelper
import com.droidshadow.companion.ui.CategoryState
import com.droidshadow.companion.ui.ConnectionBanner
import com.droidshadow.companion.ui.MainUiState
import com.droidshadow.companion.ui.MainViewModel
import com.droidshadow.companion.ui.SyncResult
import com.droidshadow.companion.ui.haptics.HapticEngine
import com.droidshadow.companion.ui.theme.DroidShadowTheme
import com.droidshadow.companion.ui.theme.PrismAmber
import kotlinx.coroutines.launch
import com.droidshadow.companion.ui.theme.PrismCobalt
import com.droidshadow.companion.ui.theme.PrismCoral
import com.droidshadow.companion.ui.theme.PrismEmerald
import com.droidshadow.companion.ui.theme.PrismViolet

class MainActivity : ComponentActivity() {
    override fun attachBaseContext(newBase: Context) {
        super.attachBaseContext(LocaleHelper.wrap(newBase))
    }
    data class RemoteSyncRequest(
        val seq: Int,
        val port: Int,
        val token: String?,
        val structuredOnly: Boolean = false,
        val preferLan: Boolean = false,
    )
    data class RemoteHybridSyncRequest(
        val seq: Int,
        val hybridSessionId: String,
        val hardwareDeviceId: String,
    )
    data class DeepLinkPairRequest(val seq: Int, val uri: String)
    data class RemoteRestoreRequest(
        val seq: Int,
        val port: Int,
        val token: String?,
        val snapshotId: String?,
        val kindsCsv: String?,
        val filterId: String?,
        val selectedCount: Int,
        val preferLan: Boolean = false,
    )
    data class HardwareIdentityRequest(
        val seq: Int,
        val hardwareDeviceId: String,
        val deviceModel: String,
    )

    private val remoteSyncReq = mutableStateOf<RemoteSyncRequest?>(null)
    private val remoteHybridSyncReq = mutableStateOf<RemoteHybridSyncRequest?>(null)
    private val deepLinkPairReq = mutableStateOf<DeepLinkPairRequest?>(null)
    private val remoteRestoreReq = mutableStateOf<RemoteRestoreRequest?>(null)
    private val hardwareIdentityReq = mutableStateOf<HardwareIdentityRequest?>(null)
    private var syncSeq = 0
    private var hybridSyncSeq = 0
    private var pairSeq = 0
    private var restoreSeq = 0
    private var identitySeq = 0

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        captureIntent(intent)
        setContent {
            DroidShadowTheme {
                DroidShadowCompanionScreen(
                    remoteSyncRequest = remoteSyncReq.value,
                    remoteHybridSyncRequest = remoteHybridSyncReq.value,
                    deepLinkPairRequest = deepLinkPairReq.value,
                    remoteRestoreRequest = remoteRestoreReq.value,
                    hardwareIdentityRequest = hardwareIdentityReq.value,
                )
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        captureIntent(intent)
    }

    private fun captureIntent(intent: Intent?) {
        if (intent == null) return

        val hwDeviceId = intent.getStringExtra(EXTRA_HARDWARE_DEVICE_ID)?.trim().orEmpty()
        val hwDeviceModel = intent.getStringExtra(EXTRA_HARDWARE_DEVICE_MODEL)?.trim().orEmpty()
        if (hwDeviceId.isNotEmpty()) {
            identitySeq += 1
            hardwareIdentityReq.value = HardwareIdentityRequest(
                seq = identitySeq,
                hardwareDeviceId = hwDeviceId,
                deviceModel = hwDeviceModel,
            )
        }

        val dataUri = intent.data
        if (intent.action == Intent.ACTION_VIEW && dataUri?.scheme == "droidshadow" && dataUri.host == "pair") {
            pairSeq += 1
            deepLinkPairReq.value = DeepLinkPairRequest(seq = pairSeq, uri = dataUri.toString())
            return
        }

        if (intent.action == "com.droidshadow.companion.ACTION_RESTORE_PERSONAL") {
            val port = intent.getIntExtra("server_port", 0)
            val token = intent.getStringExtra("token")
            val snapshotId = intent.getStringExtra("snapshot_id")
            val kindsCsv = intent.getStringExtra("kinds")
            val filterId = intent.getStringExtra("filter_id")
            val selectedCount = intent.getIntExtra("selected_count", 0)
            val preferLan = intent.getBooleanExtra("prefer_lan", false)
            restoreSeq += 1
            remoteRestoreReq.value = RemoteRestoreRequest(
                seq = restoreSeq,
                port = port,
                token = token,
                snapshotId = snapshotId,
                kindsCsv = kindsCsv,
                filterId = filterId,
                selectedCount = selectedCount,
                preferLan = preferLan,
            )
            return
        }

        if (intent.action == ACTION_HYBRID_SYNC) {
            val hybridSessionId = intent.getStringExtra(EXTRA_HYBRID_SESSION_ID)?.trim().orEmpty()
            if (com.droidshadow.companion.net.DroidShadowClient.isValidHybridSessionId(hybridSessionId)) {
                hybridSyncSeq += 1
                remoteHybridSyncReq.value = RemoteHybridSyncRequest(
                    seq = hybridSyncSeq,
                    hybridSessionId = hybridSessionId,
                    hardwareDeviceId = hwDeviceId,
                )
            }
            return
        }

        val isSyncAction = intent.action == "com.droidshadow.companion.ACTION_SYNC_NOW"
        val autoSync = intent.getBooleanExtra("auto_sync", false)
        if (!isSyncAction && !autoSync) return

        val port = intent.getIntExtra("server_port", 0)
        val token = intent.getStringExtra("token")
        val structuredOnly = intent.getBooleanExtra("structured_only", false)
        val preferLan = intent.getBooleanExtra("prefer_lan", false)
        syncSeq += 1
        remoteSyncReq.value = RemoteSyncRequest(
            seq = syncSeq,
            port = port,
            token = token,
            structuredOnly = structuredOnly,
            preferLan = preferLan,
        )
    }

    companion object {
        const val ACTION_HYBRID_SYNC = "com.droidshadow.companion.ACTION_HYBRID_SYNC"
        const val EXTRA_HYBRID_SESSION_ID = "hybrid_session_id"
        const val EXTRA_HARDWARE_DEVICE_ID = "hardware_device_id"
        const val EXTRA_HARDWARE_DEVICE_MODEL = "hardware_device_model"
    }
}

@Composable
fun DroidShadowCompanionScreen(
    vm: MainViewModel = viewModel(),
    remoteSyncRequest: MainActivity.RemoteSyncRequest? = null,
    remoteHybridSyncRequest: MainActivity.RemoteHybridSyncRequest? = null,
    deepLinkPairRequest: MainActivity.DeepLinkPairRequest? = null,
    remoteRestoreRequest: MainActivity.RemoteRestoreRequest? = null,
    hardwareIdentityRequest: MainActivity.HardwareIdentityRequest? = null,
) {
    val state by vm.uiState.collectAsStateWithLifecycle()
    val view = LocalView.current
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val haptics = remember(view) { HapticEngine(view) }
    val lastHandledSeq = remember { mutableIntStateOf(0) }
    val lastHandledHybridSeq = remember { mutableIntStateOf(0) }
    val lastHandledPairSeq = remember { mutableIntStateOf(0) }
    val lastHandledRestoreSeq = remember { mutableIntStateOf(0) }
    val lastHandledIdentitySeq = remember { mutableIntStateOf(0) }
    val tabTitles = listOf(
        stringResource(R.string.tab_backup),
        stringResource(R.string.tab_restore),
        stringResource(R.string.tab_settings),
    )
    val pagerState = rememberPagerState(initialPage = 0, pageCount = { tabTitles.size })
    val coroutineScope = rememberCoroutineScope()
    var lastSettledPage by remember { mutableIntStateOf(0) }
    var suppressedHapticTarget by remember { mutableIntStateOf(-1) }
    var pendingAdbDebugPrompt by remember { mutableStateOf<AdbDebuggingStatus?>(null) }

    LaunchedEffect(pagerState) {
        snapshotFlow { pagerState.settledPage }.collect { page ->
            if (page != lastSettledPage) {
                if (page != suppressedHapticTarget) {
                    haptics.snap()
                }
                suppressedHapticTarget = -1
                lastSettledPage = page
            }
        }
    }

    val switchToTab: suspend (Int) -> Unit = { target ->
        if (pagerState.currentPage != target) {
            suppressedHapticTarget = target
            pagerState.animateScrollToPage(target)
        }
    }

    val keepScreenOn = state.pcAdbRunning || state.syncing
    DisposableEffect(keepScreenOn, context) {
        val activity = context.findActivity()
        if (keepScreenOn) {
            activity?.window?.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        } else {
            activity?.window?.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        }
        onDispose {
            activity?.window?.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        }
    }

    DisposableEffect(lifecycleOwner, vm) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                pendingAdbDebugPrompt?.let {
                    val refreshed = AdbDebuggingHelper.inspect(context)
                    pendingAdbDebugPrompt = if (refreshed.shouldPromptBeforeAdbSync) refreshed else null
                }
                vm.refreshPcAdbStatusIfRunning {
                    view.post { haptics.success() }
                }
                vm.syncExcludesWithServer()
                vm.syncAdbPrefsWithServer()
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    LaunchedEffect(remoteSyncRequest) {
        val req = remoteSyncRequest ?: return@LaunchedEffect
        if (req.seq > lastHandledSeq.intValue) {
            lastHandledSeq.intValue = req.seq
            coroutineScope.launch { switchToTab(0) }
            vm.handleRemoteSyncIntent(req.port, req.token, req.structuredOnly, req.preferLan)
        }
    }

    LaunchedEffect(remoteHybridSyncRequest) {
        val req = remoteHybridSyncRequest ?: return@LaunchedEffect
        if (req.seq > lastHandledHybridSeq.intValue) {
            lastHandledHybridSeq.intValue = req.seq
            coroutineScope.launch { switchToTab(0) }
            vm.handleHybridSyncIntent(req.hybridSessionId, req.hardwareDeviceId) {
                view.post { haptics.success() }
            }
        }
    }

    LaunchedEffect(deepLinkPairRequest) {
        val req = deepLinkPairRequest ?: return@LaunchedEffect
        if (req.seq > lastHandledPairSeq.intValue) {
            lastHandledPairSeq.intValue = req.seq
            coroutineScope.launch { switchToTab(2) }
            vm.pairWithUri(req.uri) {
                view.post { haptics.success() }
            }
        }
    }

    LaunchedEffect(remoteRestoreRequest) {
        val req = remoteRestoreRequest ?: return@LaunchedEffect
        if (req.seq > lastHandledRestoreSeq.intValue) {
            lastHandledRestoreSeq.intValue = req.seq
            coroutineScope.launch { switchToTab(1) }
            vm.handleRemoteRestoreIntent(
                serverPort = req.port,
                token = req.token,
                snapshotId = req.snapshotId,
                kindsCsv = req.kindsCsv,
                filterId = req.filterId,
                selectedCount = req.selectedCount,
                preferLan = req.preferLan,
            )
        }
    }

    LaunchedEffect(hardwareIdentityRequest) {
        val req = hardwareIdentityRequest ?: return@LaunchedEffect
        if (req.seq > lastHandledIdentitySeq.intValue) {
            lastHandledIdentitySeq.intValue = req.seq
            vm.onCandidateHardwareIdentity(req.hardwareDeviceId, req.deviceModel)
        }
    }

    val permLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestMultiplePermissions(),
    ) {
        vm.refreshPermissionsAndCounts()
        vm.refreshWritePermissions()
    }

    val writePermLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestMultiplePermissions(),
    ) {
        vm.refreshWritePermissions()
    }

    val defaultSmsLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.StartActivityForResult(),
    ) {
        vm.refreshWritePermissions()
    }

    val storagePermLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.StartActivityForResult(),
    ) {
        vm.refreshPermissionsAndCounts()
    }

    val qrLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.StartActivityForResult(),
    ) { result ->
        if (result.resultCode != Activity.RESULT_OK) return@rememberLauncherForActivityResult
        val raw = result.data?.getStringExtra(QrScannerActivity.EXTRA_QR_CONTENT)
            ?: return@rememberLauncherForActivityResult
        vm.pairWithUri(raw) {
            view.post { haptics.success() }
        }
    }

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
    ) { innerPadding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .safeDrawingPadding(),
        ) {
            TabRow(
                selectedTabIndex = pagerState.currentPage,
                containerColor = MaterialTheme.colorScheme.surface,
            ) {
                tabTitles.forEachIndexed { idx, title ->
                    Tab(
                        selected = pagerState.currentPage == idx,
                        onClick = {
                            if (pagerState.currentPage != idx) {
                                haptics.tap()
                                coroutineScope.launch {
                                    switchToTab(idx)
                                }
                            }
                        },
                        text = {
                            Text(
                                text = title,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                                fontWeight = if (pagerState.currentPage == idx) FontWeight.SemiBold else FontWeight.Normal,
                            )
                        },
                    )
                }
            }

            HorizontalPager(
                state = pagerState,
                beyondViewportPageCount = 1,
                modifier = Modifier.fillMaxSize(),
            ) { page ->
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .verticalScroll(rememberScrollState())
                        .padding(horizontal = 20.dp, vertical = 18.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    when (page) {
                    0 -> {
                        HeroCard()

                        // Mode 1: App Direct Wireless Backup (mTLS)
                        Card(
                            shape = RoundedCornerShape(20.dp),
                            colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                        ) {
                            Column(
                                modifier = Modifier.padding(18.dp),
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                Text(
                                    text = stringResource(R.string.mode_wireless_title),
                                    style = MaterialTheme.typography.titleMedium,
                                    fontWeight = FontWeight.SemiBold,
                                )
                                Text(
                                    text = stringResource(R.string.mode_wireless_notice),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )

                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Text(
                                        text = stringResource(R.string.categories_section_title),
                                        style = MaterialTheme.typography.titleSmall,
                                        fontWeight = FontWeight.SemiBold,
                                        modifier = Modifier.weight(1f),
                                    )
                                    val missing = vm.missingPermissions()
                                    if (missing.isNotEmpty()) {
                                        OutlinedButton(
                                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                                            onClick = {
                                                haptics.tap()
                                                permLauncher.launch(missing)
                                            },
                                        ) {
                                            Text(
                                                text = stringResource(R.string.btn_grant_permissions),
                                                maxLines = 1,
                                                softWrap = false,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                    }
                                }

                                state.categories.forEach { cat ->
                                    CategoryRow(
                                        cat = cat,
                                        enabled = !state.syncing,
                                        onToggle = { checked ->
                                            haptics.snap()
                                            vm.toggleCategory(cat.kind, checked)
                                        },
                                    )
                                }

                                if (state.syncing) {
                                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                        if (state.progressText.isNotBlank()) {
                                            Text(
                                                text = state.progressText,
                                                style = MaterialTheme.typography.bodySmall,
                                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                            )
                                        }
                                        LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                                    }
                                }

                                when (val res = state.syncResult) {
                                    SyncResult.None -> Unit
                                    is SyncResult.Success -> {
                                        val successText = if (res.fileBackupIncluded) {
                                            stringResource(
                                                R.string.sync_success_with_files,
                                                res.snapshotId,
                                                res.datasetsCount,
                                                res.filesUploaded,
                                                res.filesUnchanged,
                                            )
                                        } else {
                                            stringResource(R.string.sync_success, res.snapshotId, res.datasetsCount)
                                        }
                                        StatusBox(
                                            text = successText,
                                            accent = PrismEmerald,
                                        )
                                    }
                                    is SyncResult.HybridHandedOff -> {
                                        StatusBox(
                                            text = stringResource(
                                                R.string.sync_hybrid_handed_off,
                                                res.datasetsCount,
                                                res.filesUploaded,
                                                res.filesUnchanged,
                                            ),
                                            accent = PrismEmerald,
                                        )
                                    }
                                    is SyncResult.Failure -> {
                                        StatusBox(
                                            text = res.message,
                                            accent = MaterialTheme.colorScheme.error,
                                        )
                                    }
                                }

                                Button(
                                    enabled = !state.syncing,
                                    onClick = {
                                        haptics.toggle()
                                        vm.syncSelected {
                                            view.post { haptics.success() }
                                        }
                                    },
                                    shape = RoundedCornerShape(999.dp),
                                    colors = ButtonDefaults.buttonColors(containerColor = PrismViolet),
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .height(50.dp),
                                ) {
                                    Text(
                                        text = if (state.syncing) {
                                            stringResource(R.string.btn_syncing)
                                        } else {
                                            stringResource(R.string.btn_sync_now)
                                        },
                                        fontWeight = FontWeight.SemiBold,
                                    )
                                }
                            }
                        }

                        // Mode 2: Trigger PC-side ADB Backup remotely
                        Card(
                            shape = RoundedCornerShape(20.dp),
                            colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                        ) {
                            Column(
                                modifier = Modifier.padding(18.dp),
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                Text(
                                    text = stringResource(R.string.mode_pc_adb_title),
                                    style = MaterialTheme.typography.titleMedium,
                                    fontWeight = FontWeight.SemiBold,
                                )
                                Text(
                                    text = stringResource(R.string.mode_pc_adb_notice),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )

                                if (state.pcAdbRunning) {
                                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                        if (state.pcAdbStatusText.isNotBlank()) {
                                            Text(
                                                text = state.pcAdbStatusText,
                                                style = MaterialTheme.typography.bodySmall,
                                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                            )
                                        }
                                        LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                                    }
                                }

                                if (state.pcAdbSuccessId.isNotBlank()) {
                                    StatusBox(
                                        text = stringResource(R.string.pc_adb_success, state.pcAdbSuccessId),
                                        accent = PrismEmerald,
                                    )
                                } else if (state.pcAdbError.isNotBlank()) {
                                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                        StatusBox(
                                            text = stringResource(R.string.pc_adb_failed, state.pcAdbError),
                                            accent = MaterialTheme.colorScheme.error,
                                        )
                                        TextButton(
                                            onClick = {
                                                haptics.tap()
                                                AdbDebuggingHelper.openAdbDebuggingSettings(context)
                                            },
                                            contentPadding = PaddingValues(horizontal = 4.dp, vertical = 2.dp),
                                        ) {
                                            Text(
                                                text = stringResource(R.string.adb_debug_dialog_btn_open_dev),
                                                style = MaterialTheme.typography.labelMedium,
                                                fontWeight = FontWeight.SemiBold,
                                            )
                                        }
                                    }
                                }

                                OutlinedButton(
                                    enabled = !state.pcAdbRunning && !state.syncing,
                                    onClick = {
                                        haptics.toggle()
                                        val debugStatus = AdbDebuggingHelper.inspect(context)
                                        if (debugStatus.shouldPromptBeforeAdbSync) {
                                            pendingAdbDebugPrompt = debugStatus
                                        } else {
                                            vm.triggerPcAdbBackup {
                                                view.post { haptics.success() }
                                            }
                                        }
                                    },
                                    shape = RoundedCornerShape(999.dp),
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .height(48.dp),
                                ) {
                                    Text(
                                        text = if (state.pcAdbRunning) {
                                            state.pcAdbStatusText.ifBlank { stringResource(R.string.pc_adb_starting) }
                                        } else {
                                            stringResource(R.string.btn_trigger_pc_adb)
                                        },
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }

                                val captureToggleEnabled = !state.pcAdbRunning && !state.syncing
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(12.dp))
                                        .toggleable(
                                            value = state.captureHomescreen,
                                            enabled = captureToggleEnabled,
                                            role = Role.Checkbox,
                                            onValueChange = { checked ->
                                                haptics.snap()
                                                vm.setCaptureHomescreen(checked)
                                            },
                                        )
                                        .padding(horizontal = 4.dp, vertical = 4.dp),
                                ) {
                                    Checkbox(
                                        checked = state.captureHomescreen,
                                        onCheckedChange = null,
                                        enabled = captureToggleEnabled,
                                    )
                                    Column(
                                        verticalArrangement = Arrangement.spacedBy(2.dp),
                                        modifier = Modifier.weight(1f),
                                    ) {
                                        Text(
                                            text = stringResource(R.string.capture_homescreen_label),
                                            style = MaterialTheme.typography.bodyMedium,
                                            fontWeight = FontWeight.Medium,
                                            color = if (captureToggleEnabled) {
                                                MaterialTheme.colorScheme.onSurface
                                            } else {
                                                MaterialTheme.colorScheme.onSurfaceVariant
                                            },
                                        )
                                        Text(
                                            text = stringResource(R.string.capture_homescreen_hint),
                                            style = MaterialTheme.typography.bodySmall,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                        )
                                    }
                                }
                            }
                        }
                    }

                    1 -> {
                        RestorePersonalCard(
                            state = state,
                            missingWritePerms = vm.missingWritePermissions(),
                            onLoadSnapshots = {
                                haptics.tap()
                                vm.loadVaultSnapshots()
                            },
                            onSelectSnapshot = { id ->
                                haptics.snap()
                                vm.selectRestoreSnapshot(id)
                            },
                            onToggleKind = { kind ->
                                haptics.snap()
                                vm.toggleRestoreKind(kind)
                            },
                            onGrantWritePerms = { missing ->
                                haptics.tap()
                                writePermLauncher.launch(missing)
                            },
                            onRequestDefaultSms = {
                                haptics.tap()
                                val intent = DefaultSmsHelper.createRequestDefaultSmsIntent(context)
                                if (intent != null) {
                                    defaultSmsLauncher.launch(intent)
                                }
                            },
                            onOpenDefaultApps = {
                                haptics.tap()
                                context.startActivity(DefaultSmsHelper.createManageDefaultAppsIntent())
                            },
                            onClearFilter = {
                                haptics.snap()
                                vm.clearRestoreFilter()
                            },
                            onRestoreNow = {
                                haptics.toggle()
                                vm.restoreSelectedPersonalData {
                                    view.post { haptics.success() }
                                }
                            },
                        )
                    }

                    else -> {
                        SettingsSectionHeader(
                            step = "01",
                            title = stringResource(R.string.settings_sec_lang_title),
                            subtitle = stringResource(R.string.settings_sec_lang_sub),
                        )
                        LanguageSelectorCard(
                            currentTag = state.appLocaleTag,
                            onSelectTag = { tag ->
                                haptics.snap()
                                if (state.appLocaleTag != tag) {
                                    vm.updateAppLocale(tag)
                                    (context as? Activity)?.recreate()
                                }
                            },
                        )

                        Spacer(modifier = Modifier.height(2.dp))
                        SettingsSectionHeader(
                            step = "02",
                            title = stringResource(R.string.settings_sec_identity_title),
                            subtitle = stringResource(R.string.settings_sec_identity_sub),
                        )
                        DeviceIdentityCard(
                            state = state,
                            onSyncFromPc = {
                                haptics.tap()
                                vm.syncHardwareIdentityFromPc()
                            },
                        )

                        Spacer(modifier = Modifier.height(2.dp))
                        SettingsSectionHeader(
                            step = "03",
                            title = stringResource(R.string.settings_sec_mtls_title),
                            subtitle = stringResource(R.string.settings_sec_mtls_sub),
                        )
                        MtlsPairingCard(
                            state = state,
                            onScanQR = {
                                haptics.tap()
                                qrLauncher.launch(Intent(context, QrScannerActivity::class.java))
                            },
                            onPairUri = { uri ->
                                haptics.toggle()
                                vm.pairWithUri(uri) {
                                    view.post { haptics.success() }
                                }
                            },
                            onUnpair = {
                                haptics.tap()
                                vm.unpairMtls()
                            },
                        )

                        Spacer(modifier = Modifier.height(2.dp))
                        SettingsSectionHeader(
                            step = "04",
                            title = stringResource(R.string.settings_sec_conn_title),
                            subtitle = stringResource(R.string.settings_sec_conn_sub),
                        )
                        Card(
                            shape = RoundedCornerShape(20.dp),
                            colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                        ) {
                            Column(
                                modifier = Modifier.padding(18.dp),
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                if (state.mtlsPaired && state.mtlsServerUrl.isNotBlank()) {
                                    Text(
                                        text = stringResource(R.string.conn_prefill_mtls_hint, state.mtlsServerUrl),
                                        style = MaterialTheme.typography.labelSmall,
                                        color = PrismEmerald,
                                    )
                                }

                                OutlinedTextField(
                                    value = state.serverUrl,
                                    onValueChange = vm::updateServerUrl,
                                    label = { Text(stringResource(R.string.server_url_label)) },
                                    placeholder = { Text(stringResource(R.string.server_url_hint)) },
                                    singleLine = true,
                                    modifier = Modifier.fillMaxWidth(),
                                )

                                OutlinedTextField(
                                    value = state.token,
                                    onValueChange = vm::updateToken,
                                    label = { Text(stringResource(R.string.server_token_label)) },
                                    placeholder = { Text(stringResource(R.string.server_token_hint)) },
                                    singleLine = true,
                                    visualTransformation = PasswordVisualTransformation(),
                                    modifier = Modifier.fillMaxWidth(),
                                )

                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    OutlinedButton(
                                        enabled = !state.checkingHealth && !state.syncing,
                                        onClick = {
                                            haptics.tap()
                                            vm.testConnection()
                                        },
                                    ) {
                                        Text(
                                            text = if (state.checkingHealth) {
                                                stringResource(R.string.btn_testing_connection)
                                            } else {
                                                stringResource(R.string.btn_test_connection)
                                            },
                                        )
                                    }
                                }

                                ConnectionStatusBanner(state.connectionBanner)
                            }
                        }

                        Spacer(modifier = Modifier.height(2.dp))
                        SettingsSectionHeader(
                            step = "05",
                            title = stringResource(R.string.settings_sec_files_title),
                            subtitle = stringResource(R.string.settings_sec_files_sub),
                        )
                        FileBackupCard(
                            state = state,
                            onToggleEnabled = { checked ->
                                haptics.snap()
                                vm.toggleFileBackup(checked)
                            },
                            onGrantStorage = {
                                haptics.tap()
                                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                                    val intent = Intent(
                                        Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION,
                                        Uri.parse("package:${context.packageName}"),
                                    )
                                    try {
                                        storagePermLauncher.launch(intent)
                                    } catch (_: Exception) {
                                        storagePermLauncher.launch(Intent(Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION))
                                    }
                                } else {
                                    permLauncher.launch(arrayOf(Manifest.permission.READ_EXTERNAL_STORAGE))
                                }
                            },
                            onAddExclude = { pat ->
                                haptics.snap()
                                vm.addExcludePattern(pat)
                            },
                            onRemoveExclude = { pat ->
                                haptics.tap()
                                vm.removeExcludePattern(pat)
                            },
                            onResetExcludes = {
                                haptics.snap()
                                vm.resetDefaultExcludes()
                            },
                            onClearExcludes = {
                                haptics.tap()
                                vm.clearAllExcludes()
                            },
                        )

                        Spacer(modifier = Modifier.height(2.dp))
                        SettingsSectionHeader(
                            step = "06",
                            title = stringResource(R.string.settings_sec_bg_title),
                            subtitle = stringResource(R.string.settings_sec_bg_sub),
                        )
                        BackgroundSyncCard(
                            state = state,
                            onUpdate = { enabled, hours, charging ->
                                haptics.snap()
                                vm.updateBackgroundSync(enabled, hours, charging)
                            },
                        )

                        Surface(
                            shape = RoundedCornerShape(16.dp),
                            color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.6f),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Column(modifier = Modifier.padding(14.dp)) {
                                Text(
                                    text = stringResource(R.string.usb_tip_title),
                                    style = MaterialTheme.typography.labelLarge,
                                    fontWeight = FontWeight.SemiBold,
                                )
                                Spacer(modifier = Modifier.height(4.dp))
                                Text(
                                    text = stringResource(R.string.usb_tip_body),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                    }
                }
            }
        }
    }

    state.pendingHardwareConfirmation?.let { pending ->
        HardwareIdentityConfirmDialog(
            pending = pending,
            onConfirm = {
                vm.confirmHardwareIdentityBinding {
                    view.post { haptics.success() }
                }
            },
            onDismiss = {
                haptics.tap()
                vm.dismissHardwareIdentityConfirmation()
            },
        )
    }

    pendingAdbDebugPrompt?.let { debugStatus ->
        AdbDebuggingPromptDialog(
            status = debugStatus,
            onOpenSettings = {
                haptics.tap()
                pendingAdbDebugPrompt = null
                AdbDebuggingHelper.openAdbDebuggingSettings(context, debugStatus)
            },
            onContinueAnyway = {
                haptics.toggle()
                pendingAdbDebugPrompt = null
                vm.triggerPcAdbBackup {
                    view.post { haptics.success() }
                }
            },
            onDismiss = {
                haptics.tap()
                pendingAdbDebugPrompt = null
            },
        )
    }
}

private tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}

@Composable
private fun SettingsSectionHeader(
    step: String,
    title: String,
    subtitle: String,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 2.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Surface(
            shape = RoundedCornerShape(8.dp),
            color = PrismCobalt.copy(alpha = 0.14f),
        ) {
            Text(
                text = step,
                color = PrismCobalt,
                style = MaterialTheme.typography.labelMedium,
                fontWeight = FontWeight.Bold,
                modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
            )
        }
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = title,
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.Bold,
            )
            Text(
                text = subtitle,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun LanguageSelectorCard(
    currentTag: String,
    onSelectTag: (String) -> Unit,
) {
    val options = listOf(
        "" to stringResource(R.string.lang_system),
        "en" to "English",
        "zh-CN" to "简体中文",
        "zh-TW" to "繁體(台灣)",
        "zh-HK" to "繁體(香港)",
        "ja" to "日本語",
        "ko" to "한국어",
        "fr" to "Français",
        "es" to "Español",
    )
    Card(
        shape = RoundedCornerShape(20.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
    ) {
        FlowRow(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            options.forEach { (tag, label) ->
                FilterChip(
                    selected = currentTag == tag,
                    onClick = { onSelectTag(tag) },
                    label = {
                        Text(
                            text = label,
                            maxLines = 1,
                            softWrap = false,
                        )
                    },
                )
            }
        }
    }
}

@Composable
private fun DeviceIdentityCard(
    state: MainUiState,
    onSyncFromPc: () -> Unit,
) {
    val badgeColor = if (state.hardwareDeviceBound) PrismEmerald else PrismAmber

    Card(
        shape = RoundedCornerShape(20.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
    ) {
        Column(
            modifier = Modifier.padding(18.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = stringResource(R.string.identity_card_title),
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.weight(1f),
                )
                Surface(
                    shape = RoundedCornerShape(999.dp),
                    color = badgeColor.copy(alpha = 0.14f),
                ) {
                    Text(
                        text = if (state.hardwareDeviceBound) {
                            stringResource(R.string.identity_status_bound)
                        } else {
                            stringResource(R.string.identity_status_unbound)
                        },
                        color = badgeColor,
                        style = MaterialTheme.typography.labelSmall,
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                    )
                }
            }

            Surface(
                shape = RoundedCornerShape(12.dp),
                color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(
                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Text(
                        text = if (state.hardwareDeviceBound) {
                            stringResource(R.string.identity_label_hardware_id)
                        } else {
                            stringResource(R.string.identity_label_temp_id)
                        },
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Text(
                        text = state.effectiveDeviceId,
                        style = MaterialTheme.typography.bodyMedium,
                        fontFamily = FontFamily.Monospace,
                        fontWeight = FontWeight.SemiBold,
                    )
                    if (state.hardwareDeviceBound && state.hardwareDeviceModel.isNotBlank()) {
                        Text(
                            text = state.hardwareDeviceModel,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }

            Text(
                text = if (state.hardwareDeviceBound) {
                    stringResource(R.string.identity_bound_subtitle)
                } else {
                    stringResource(R.string.identity_unbound_guidance)
                },
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )

            if (!state.hardwareDeviceBound) {
                if (state.identitySyncing) {
                    LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                }
                OutlinedButton(
                    enabled = !state.identitySyncing && !state.syncing,
                    onClick = onSyncFromPc,
                    shape = RoundedCornerShape(999.dp),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(
                        text = if (state.identitySyncing) {
                            stringResource(R.string.btn_syncing_hardware_id)
                        } else {
                            stringResource(R.string.btn_sync_hardware_id)
                        },
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            if (state.identitySyncMessage.isNotBlank()) {
                StatusBox(text = state.identitySyncMessage, accent = PrismEmerald)
            }
            if (state.identitySyncError.isNotBlank()) {
                StatusBox(text = state.identitySyncError, accent = MaterialTheme.colorScheme.error)
            }
        }
    }
}

@Composable
private fun HardwareIdentityConfirmDialog(
    pending: PendingHardwareIdentityConfirmation,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    val accent = if (pending.isMismatch) PrismCoral else PrismCobalt
    AlertDialog(
        onDismissRequest = onDismiss,
        title = {
            Text(
                text = if (pending.isMismatch) {
                    stringResource(R.string.identity_dialog_mismatch_title)
                } else {
                    stringResource(R.string.identity_dialog_bind_title)
                },
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.Bold,
            )
        },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(
                    text = if (pending.isMismatch) {
                        stringResource(R.string.identity_dialog_mismatch_body)
                    } else {
                        stringResource(R.string.identity_dialog_bind_body)
                    },
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )

                if (pending.isMismatch && pending.currentDeviceId.isNotBlank()) {
                    Surface(
                        shape = RoundedCornerShape(10.dp),
                        color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.6f),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Column(
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = stringResource(R.string.identity_dialog_label_current),
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            Text(
                                text = pending.currentDeviceId,
                                style = MaterialTheme.typography.bodyMedium,
                                fontFamily = FontFamily.Monospace,
                                fontWeight = FontWeight.Medium,
                            )
                        }
                    }
                }

                Surface(
                    shape = RoundedCornerShape(10.dp),
                    color = accent.copy(alpha = 0.12f),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Text(
                            text = if (pending.isMismatch) {
                                stringResource(R.string.identity_dialog_label_incoming)
                            } else {
                                stringResource(R.string.identity_label_hardware_id)
                            },
                            style = MaterialTheme.typography.labelSmall,
                            color = accent,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(
                            text = pending.incomingDeviceId,
                            style = MaterialTheme.typography.bodyMedium,
                            fontFamily = FontFamily.Monospace,
                            fontWeight = FontWeight.SemiBold,
                        )
                        if (pending.incomingDeviceModel.isNotBlank()) {
                            Spacer(modifier = Modifier.height(2.dp))
                            Text(
                                text = "${stringResource(R.string.identity_dialog_label_model)}: ${pending.incomingDeviceModel}",
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
            }
        },
        confirmButton = {
            Button(
                onClick = onConfirm,
                colors = ButtonDefaults.buttonColors(
                    containerColor = if (pending.isMismatch) PrismCoral else PrismViolet,
                ),
            ) {
                Text(
                    text = if (pending.isMismatch) {
                        stringResource(R.string.identity_dialog_btn_replace)
                    } else {
                        stringResource(R.string.identity_dialog_btn_confirm)
                    },
                    fontWeight = FontWeight.SemiBold,
                )
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text(
                    text = if (pending.isMismatch) {
                        stringResource(R.string.identity_dialog_btn_keep)
                    } else {
                        stringResource(R.string.identity_dialog_btn_cancel)
                    },
                )
            }
        },
    )
}

@Composable
private fun AdbDebuggingPromptDialog(
    status: AdbDebuggingStatus,
    onOpenSettings: () -> Unit,
    onContinueAnyway: () -> Unit,
    onDismiss: () -> Unit,
) {
    val bodyRes = when {
        !status.developerOptionsEnabled -> R.string.adb_debug_dialog_body_unlock_dev
        status.wirelessDebuggingSupported -> R.string.adb_debug_dialog_body_dev_ready
        else -> R.string.adb_debug_dialog_body_dev_ready_usb_only
    }
    val openBtnRes = if (status.developerOptionsEnabled) {
        R.string.adb_debug_dialog_btn_open_dev
    } else {
        R.string.adb_debug_dialog_btn_open_about
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = {
            Text(
                text = stringResource(R.string.adb_debug_dialog_title),
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.Bold,
            )
        },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(
                    text = stringResource(bodyRes),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )

                Surface(
                    shape = RoundedCornerShape(10.dp),
                    color = PrismAmber.copy(alpha = 0.12f),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Text(
                            text = stringResource(R.string.adb_debug_status_usb_off),
                            style = MaterialTheme.typography.labelMedium,
                            color = PrismAmber,
                            fontWeight = FontWeight.SemiBold,
                        )
                        if (status.wirelessDebuggingSupported) {
                            Text(
                                text = stringResource(R.string.adb_debug_status_wireless_off),
                                style = MaterialTheme.typography.labelMedium,
                                color = PrismAmber,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }
                }

                TextButton(
                    onClick = onContinueAnyway,
                    contentPadding = PaddingValues(horizontal = 4.dp, vertical = 2.dp),
                ) {
                    Text(
                        text = stringResource(R.string.adb_debug_dialog_btn_continue),
                        style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        },
        confirmButton = {
            Button(
                onClick = onOpenSettings,
                colors = ButtonDefaults.buttonColors(containerColor = PrismViolet),
            ) {
                Text(
                    text = stringResource(openBtnRes),
                    fontWeight = FontWeight.SemiBold,
                )
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text(text = stringResource(R.string.identity_dialog_btn_cancel))
            }
        },
    )
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun MtlsPairingCard(
    state: MainUiState,
    onScanQR: () -> Unit,
    onPairUri: (String) -> Unit,
    onUnpair: () -> Unit,
) {
    var manualUri by remember { mutableStateOf("") }

    Card(
        shape = RoundedCornerShape(20.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
    ) {
        Column(
            modifier = Modifier.padding(18.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                text = stringResource(R.string.mtls_section_title),
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.SemiBold,
            )

            if (state.mtlsPaired) {
                StatusBox(
                    text = stringResource(
                        R.string.mtls_paired_badge,
                        state.mtlsCaFingerprint.take(12),
                    ),
                    accent = PrismEmerald,
                )
            } else {
                Text(
                    text = stringResource(R.string.mtls_unpaired_desc),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Button(
                    enabled = !state.pairingInProgress,
                    onClick = onScanQR,
                    contentPadding = PaddingValues(horizontal = 16.dp, vertical = 10.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = PrismCobalt),
                ) {
                    Text(
                        text = if (state.pairingInProgress) {
                            stringResource(R.string.btn_pairing)
                        } else {
                            stringResource(R.string.btn_scan_qr)
                        },
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }

                if (state.mtlsPaired) {
                    OutlinedButton(
                        enabled = !state.pairingInProgress,
                        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 10.dp),
                        onClick = onUnpair,
                    ) {
                        Text(
                            text = stringResource(R.string.btn_unpair),
                            maxLines = 1,
                            softWrap = false,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                OutlinedTextField(
                    value = manualUri,
                    onValueChange = { manualUri = it },
                    label = { Text(stringResource(R.string.mtls_uri_label)) },
                    placeholder = { Text(stringResource(R.string.mtls_uri_hint)) },
                    singleLine = true,
                    modifier = Modifier.weight(1f),
                )
                OutlinedButton(
                    enabled = !state.pairingInProgress && manualUri.isNotBlank(),
                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
                    onClick = { onPairUri(manualUri) },
                ) {
                    Text(
                        text = stringResource(R.string.btn_pair_uri),
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            if (state.pairingMessage.isNotBlank()) {
                StatusBox(text = state.pairingMessage, accent = PrismEmerald)
            }
            if (state.pairingError.isNotBlank()) {
                StatusBox(text = state.pairingError, accent = MaterialTheme.colorScheme.error)
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun BackgroundSyncCard(
    state: MainUiState,
    onUpdate: (enabled: Boolean, intervalHours: Long, requireCharging: Boolean) -> Unit,
) {
    Card(
        shape = RoundedCornerShape(20.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
    ) {
        Column(
            modifier = Modifier.padding(18.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                text = stringResource(R.string.bg_sync_section_title),
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.SemiBold,
            )

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = stringResource(R.string.bg_sync_enable),
                    style = MaterialTheme.typography.bodyMedium,
                )
                Switch(
                    checked = state.bgSyncEnabled,
                    onCheckedChange = { checked ->
                        onUpdate(checked, state.bgIntervalHours, state.bgRequireCharging)
                    },
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = stringResource(R.string.bg_sync_charging_only),
                    style = MaterialTheme.typography.bodyMedium,
                )
                Switch(
                    checked = state.bgRequireCharging,
                    enabled = state.bgSyncEnabled,
                    onCheckedChange = { checked ->
                        onUpdate(state.bgSyncEnabled, state.bgIntervalHours, checked)
                    },
                )
            }

            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(
                    text = stringResource(R.string.bg_sync_interval_label),
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    listOf(6L, 12L, 24L).forEach { hours ->
                        FilterChip(
                            selected = state.bgIntervalHours == hours,
                            enabled = state.bgSyncEnabled,
                            onClick = {
                                onUpdate(state.bgSyncEnabled, hours, state.bgRequireCharging)
                            },
                            label = {
                                Text(
                                    text = stringResource(R.string.bg_sync_interval_hours, hours),
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            },
                        )
                    }
                }
            }

            Text(
                text = if (state.lastBgSyncSummary.isBlank()) {
                    stringResource(R.string.bg_sync_last_none)
                } else {
                    stringResource(R.string.bg_sync_last_status, state.lastBgSyncSummary)
                },
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun FileBackupCard(
    state: MainUiState,
    onToggleEnabled: (Boolean) -> Unit,
    onGrantStorage: () -> Unit,
    onAddExclude: (String) -> Unit,
    onRemoveExclude: (String) -> Unit,
    onResetExcludes: () -> Unit,
    onClearExcludes: () -> Unit,
) {
    var excludeInput by remember { mutableStateOf("") }
    val looksLikeRegex = remember(excludeInput) {
        val trimmed = excludeInput.trim()
        trimmed.contains('^') ||
            trimmed.contains('$') ||
            trimmed.contains(".*") ||
            trimmed.contains(".+") ||
            trimmed.contains("\\.")
    }
    Card(
        shape = RoundedCornerShape(20.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
    ) {
        Column(
            modifier = Modifier.padding(18.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                text = stringResource(R.string.file_backup_section_title),
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.SemiBold,
            )
            Text(
                text = stringResource(R.string.file_backup_desc),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = stringResource(R.string.file_backup_enable),
                    style = MaterialTheme.typography.bodyMedium,
                    modifier = Modifier.weight(1f),
                )
                Switch(
                    checked = state.fileBackupEnabled,
                    enabled = !state.syncing,
                    onCheckedChange = onToggleEnabled,
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = stringResource(R.string.file_backup_perm_label),
                        style = MaterialTheme.typography.bodyMedium,
                        fontWeight = FontWeight.Medium,
                    )
                    Text(
                        text = if (state.storagePermissionGranted) {
                            stringResource(R.string.perm_granted)
                        } else {
                            stringResource(R.string.perm_missing)
                        },
                        style = MaterialTheme.typography.labelSmall,
                        color = if (state.storagePermissionGranted) PrismEmerald else PrismCoral,
                    )
                }
                if (!state.storagePermissionGranted) {
                    OutlinedButton(
                        enabled = !state.syncing,
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                        onClick = onGrantStorage,
                    ) {
                        Text(
                            text = stringResource(R.string.btn_grant_all_files),
                            maxLines = 1,
                            softWrap = false,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }

            Text(
                text = stringResource(R.string.file_backup_scope_label),
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )

            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    text = stringResource(R.string.file_backup_excludes_label, state.excludePatterns.size),
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    OutlinedTextField(
                        value = excludeInput,
                        onValueChange = { excludeInput = it },
                        enabled = !state.syncing,
                        singleLine = true,
                        placeholder = {
                            Text(
                                text = stringResource(R.string.file_backup_exclude_hint),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        },
                        modifier = Modifier.weight(1f),
                    )
                    Button(
                        enabled = !state.syncing && excludeInput.trim().isNotEmpty(),
                        onClick = {
                            onAddExclude(excludeInput)
                            excludeInput = ""
                        },
                    ) {
                        Text(
                            text = stringResource(R.string.file_backup_exclude_add),
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }

                if (looksLikeRegex) {
                    Text(
                        text = stringResource(R.string.file_backup_exclude_regex_warn),
                        style = MaterialTheme.typography.labelSmall,
                        color = PrismCoral,
                    )
                }

                if (state.excludePatterns.isEmpty()) {
                    Text(
                        text = stringResource(R.string.file_backup_exclude_empty),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                } else {
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        state.excludePatterns.forEach { pat ->
                            FilterChip(
                                selected = true,
                                enabled = !state.syncing,
                                onClick = { onRemoveExclude(pat) },
                                label = {
                                    Text(
                                        text = "$pat  ×",
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                },
                            )
                        }
                    }
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    OutlinedButton(
                        enabled = !state.syncing,
                        onClick = onResetExcludes,
                    ) {
                        Text(
                            text = stringResource(R.string.file_backup_exclude_reset),
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                    OutlinedButton(
                        enabled = !state.syncing && state.excludePatterns.isNotEmpty(),
                        onClick = onClearExcludes,
                    ) {
                        Text(
                            text = stringResource(R.string.file_backup_exclude_clear),
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun HeroCard() {
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(22.dp))
            .background(
                Brush.linearGradient(
                    colors = listOf(PrismCobalt, PrismViolet, PrismCoral),
                ),
            )
            .padding(22.dp),
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = stringResource(R.string.hero_kicker),
                    color = Color.White.copy(alpha = 0.8f),
                    fontSize = 11.sp,
                    letterSpacing = 1.6.sp,
                    fontWeight = FontWeight.SemiBold,
                )
                val context = LocalContext.current
                val versionLabel = remember(context) {
                    val vName = runCatching {
                        context.packageManager.getPackageInfo(context.packageName, 0).versionName
                    }.getOrNull()?.takeIf { it.isNotBlank() } ?: "0.4.1"
                    "v$vName"
                }
                Text(
                    text = versionLabel,
                    color = Color.White.copy(alpha = 0.85f),
                    fontSize = 11.sp,
                    fontWeight = FontWeight.Medium,
                )
            }
            Text(
                text = stringResource(R.string.hero_title),
                color = Color.White,
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.Bold,
            )
            Text(
                text = stringResource(R.string.hero_subtitle),
                color = Color.White.copy(alpha = 0.9f),
                style = MaterialTheme.typography.bodyMedium,
            )
        }
    }
}

@Composable
private fun ConnectionStatusBanner(banner: ConnectionBanner) {
    when (banner) {
        ConnectionBanner.Idle -> {
            Text(
                text = stringResource(R.string.status_idle),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        is ConnectionBanner.Unlocked -> {
            StatusBox(
                text = stringResource(R.string.status_connected_unlocked, banner.version, banner.snapshots),
                accent = PrismEmerald,
            )
        }
        is ConnectionBanner.Locked -> {
            StatusBox(
                text = stringResource(R.string.status_connected_locked, banner.version),
                accent = PrismCoral,
            )
        }
        is ConnectionBanner.Error -> {
            StatusBox(
                text = stringResource(R.string.status_connection_error, banner.message),
                accent = MaterialTheme.colorScheme.error,
            )
        }
    }
}

@Composable
private fun CategoryRow(
    cat: CategoryState,
    enabled: Boolean,
    onToggle: (Boolean) -> Unit,
) {
    val (titleRes, descRes) = when (cat.kind) {
        DatasetKind.CONTACTS -> R.string.cat_contacts to R.string.cat_contacts_desc
        DatasetKind.SMS -> R.string.cat_sms to R.string.cat_sms_desc
        DatasetKind.CALL_LOGS -> R.string.cat_call_logs to R.string.cat_call_logs_desc
        DatasetKind.CALENDAR -> R.string.cat_calendar to R.string.cat_calendar_desc
    }

    Surface(
        shape = RoundedCornerShape(14.dp),
        color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.45f),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 12.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(
                modifier = Modifier
                    .weight(1f)
                    .padding(end = 10.dp),
                verticalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                Row(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = stringResource(titleRes),
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Text(
                        text = if (cat.granted) {
                            stringResource(R.string.perm_granted)
                        } else {
                            stringResource(R.string.perm_missing)
                        },
                        style = MaterialTheme.typography.labelSmall,
                        color = if (cat.granted) PrismEmerald else PrismCoral,
                    )
                }
                Text(
                    text = stringResource(descRes),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                if (cat.kind == DatasetKind.SMS) {
                    Text(
                        text = stringResource(R.string.cat_sms_sandbox_note),
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.78f),
                    )
                }
                if (cat.granted) {
                    Text(
                        text = stringResource(R.string.record_count, cat.count),
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.primary,
                    )
                }
            }

            Switch(
                checked = cat.granted && cat.enabled,
                enabled = enabled && cat.granted,
                onCheckedChange = onToggle,
            )
        }
    }
}

@Composable
private fun StatusBox(text: String, accent: Color) {
    Surface(
        shape = RoundedCornerShape(12.dp),
        color = accent.copy(alpha = 0.13f),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Text(
            text = text,
            color = accent,
            style = MaterialTheme.typography.bodySmall,
            fontWeight = FontWeight.Medium,
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 11.dp),
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RestorePersonalCard(
    state: MainUiState,
    missingWritePerms: Array<String>,
    onLoadSnapshots: () -> Unit,
    onSelectSnapshot: (String) -> Unit,
    onToggleKind: (DatasetKind) -> Unit,
    onGrantWritePerms: (Array<String>) -> Unit,
    onRequestDefaultSms: () -> Unit,
    onOpenDefaultApps: () -> Unit,
    onClearFilter: () -> Unit,
    onRestoreNow: () -> Unit,
) {
    val selectedSnap = state.vaultSnapshots.firstOrNull { it.id == state.selectedRestoreSnapshotId }
    val availableKinds = if (selectedSnap == null) {
        emptyList()
    } else {
        DatasetKind.entries.filter { it.apiKind in selectedSnap.structured.keys }
    }
    val smsSelected = DatasetKind.SMS in state.restoreKinds && DatasetKind.SMS in availableKinds

    Card(
        shape = RoundedCornerShape(20.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
    ) {
        Column(
            modifier = Modifier.padding(18.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                text = stringResource(R.string.restore_section_title),
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.SemiBold,
            )
            Text(
                text = stringResource(R.string.restore_section_desc),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )

            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                OutlinedButton(
                    enabled = !state.loadingSnapshots && !state.restoring,
                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 9.dp),
                    onClick = onLoadSnapshots,
                ) {
                    Text(
                        text = if (state.loadingSnapshots) {
                            stringResource(R.string.btn_loading_snapshots)
                        } else {
                            stringResource(R.string.btn_load_snapshots)
                        },
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }

                if (missingWritePerms.isNotEmpty()) {
                    OutlinedButton(
                        enabled = !state.restoring,
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 9.dp),
                        onClick = { onGrantWritePerms(missingWritePerms) },
                    ) {
                        Text(
                            text = stringResource(R.string.btn_grant_write_perms),
                            maxLines = 1,
                            softWrap = false,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }

            if (state.vaultSnapshots.isEmpty()) {
                Text(
                    text = stringResource(R.string.restore_snapshots_empty),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            } else {
                Text(
                    text = stringResource(R.string.restore_snapshot_label),
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    state.vaultSnapshots.forEach { snap ->
                        val shortId = snap.id.take(10)
                        val label = if (snap.deviceModel.isNotBlank()) {
                            "${snap.deviceModel} ($shortId)"
                        } else {
                            shortId
                        }
                        FilterChip(
                            selected = snap.id == state.selectedRestoreSnapshotId,
                            enabled = !state.restoring,
                            onClick = { onSelectSnapshot(snap.id) },
                            label = { Text(label) },
                        )
                    }
                }

                if (availableKinds.isNotEmpty()) {
                    Text(
                        text = stringResource(R.string.restore_datasets_label),
                        style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        availableKinds.forEach { kind ->
                            val titleRes = when (kind) {
                                DatasetKind.CONTACTS -> R.string.cat_contacts
                                DatasetKind.SMS -> R.string.cat_sms
                                DatasetKind.CALL_LOGS -> R.string.cat_call_logs
                                DatasetKind.CALENDAR -> R.string.cat_calendar
                            }
                            FilterChip(
                                selected = kind in state.restoreKinds,
                                enabled = !state.restoring,
                                onClick = { onToggleKind(kind) },
                                label = { Text(stringResource(titleRes)) },
                            )
                        }
                    }
                }
            }

            if (state.restoreFilterId.isNotBlank()) {
                Surface(
                    shape = RoundedCornerShape(12.dp),
                    color = PrismCobalt.copy(alpha = 0.12f),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(
                        modifier = Modifier.padding(12.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = stringResource(
                                R.string.restore_filter_active,
                                state.restoreFilterSelectedCount.coerceAtLeast(1),
                            ),
                            color = PrismCobalt,
                            style = MaterialTheme.typography.bodySmall,
                            fontWeight = FontWeight.Medium,
                        )
                        OutlinedButton(
                            enabled = !state.restoring,
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                            onClick = onClearFilter,
                        ) {
                            Text(
                                text = stringResource(R.string.restore_filter_clear),
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }

            if (smsSelected) {
                if (state.isDefaultSmsApp) {
                    StatusBox(
                        text = stringResource(R.string.restore_default_sms_ready),
                        accent = PrismEmerald,
                    )
                } else {
                    Surface(
                        shape = RoundedCornerShape(12.dp),
                        color = PrismCoral.copy(alpha = 0.12f),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Column(
                            modifier = Modifier.padding(12.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Text(
                                text = stringResource(R.string.restore_sms_role_note),
                                color = PrismCoral,
                                style = MaterialTheme.typography.bodySmall,
                            )
                            OutlinedButton(
                                enabled = !state.restoring,
                                onClick = onRequestDefaultSms,
                            ) {
                                Text(stringResource(R.string.btn_set_default_sms))
                            }
                        }
                    }
                }
            }

            if (state.restoring) {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (state.restoreProgressText.isNotBlank()) {
                        Text(
                            text = state.restoreProgressText,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                }
            }

            if (state.restoreError.isNotBlank()) {
                StatusBox(
                    text = state.restoreError,
                    accent = MaterialTheme.colorScheme.error,
                )
            }

            state.restoreStats.forEach { st ->
                val titleRes = when (st.kind) {
                    DatasetKind.CONTACTS -> R.string.cat_contacts
                    DatasetKind.SMS -> R.string.cat_sms
                    DatasetKind.CALL_LOGS -> R.string.cat_call_logs
                    DatasetKind.CALENDAR -> R.string.cat_calendar
                }
                val label = stringResource(titleRes)
                val msg = if (st.error.isNotBlank()) {
                    "$label: ${st.error}"
                } else {
                    stringResource(
                        R.string.restore_stat_row,
                        label,
                        st.restored,
                        st.skipped,
                        st.failed,
                    )
                }
                StatusBox(
                    text = msg,
                    accent = if (st.error.isNotBlank() || st.failed > 0) PrismCoral else PrismEmerald,
                )
            }

            if (state.smsRestoreCompletedBanner) {
                Surface(
                    shape = RoundedCornerShape(12.dp),
                    color = PrismCobalt.copy(alpha = 0.12f),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(
                        modifier = Modifier.padding(12.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = stringResource(R.string.restore_sms_switch_back),
                            color = PrismCobalt,
                            style = MaterialTheme.typography.bodySmall,
                            fontWeight = FontWeight.Medium,
                        )
                        OutlinedButton(onClick = onOpenDefaultApps) {
                            Text(stringResource(R.string.btn_open_default_apps))
                        }
                    }
                }
            }

            Button(
                enabled = !state.restoring && selectedSnap != null && state.restoreKinds.isNotEmpty(),
                onClick = onRestoreNow,
                shape = RoundedCornerShape(999.dp),
                colors = ButtonDefaults.buttonColors(containerColor = PrismCobalt),
                modifier = Modifier
                    .fillMaxWidth()
                    .height(48.dp),
            ) {
                Text(
                    text = if (state.restoring) {
                        stringResource(R.string.btn_restoring)
                    } else {
                        stringResource(R.string.btn_restore_now)
                    },
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }
    }
}
