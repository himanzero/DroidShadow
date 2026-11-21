package com.driodshadow.companion

import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import com.driodshadow.companion.model.DatasetKind
import com.driodshadow.companion.ui.CategoryState
import com.driodshadow.companion.ui.ConnectionBanner
import com.driodshadow.companion.ui.MainViewModel
import com.driodshadow.companion.ui.SyncResult
import com.driodshadow.companion.ui.haptics.HapticEngine
import com.driodshadow.companion.ui.theme.DriodShadowTheme
import com.driodshadow.companion.ui.theme.PrismCobalt
import com.driodshadow.companion.ui.theme.PrismCoral
import com.driodshadow.companion.ui.theme.PrismEmerald
import com.driodshadow.companion.ui.theme.PrismViolet

class MainActivity : ComponentActivity() {
    data class RemoteSyncRequest(val seq: Int, val port: Int, val token: String?)

    private val remoteSyncReq = mutableStateOf<RemoteSyncRequest?>(null)
    private var syncSeq = 0

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        captureSyncIntent(intent)
        setContent {
            DriodShadowTheme {
                DriodShadowCompanionScreen(remoteSyncRequest = remoteSyncReq.value)
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        captureSyncIntent(intent)
    }

    private fun captureSyncIntent(intent: Intent?) {
        if (intent == null) return
        val isSyncAction = intent.action == "com.driodshadow.companion.ACTION_SYNC_NOW"
        val autoSync = intent.getBooleanExtra("auto_sync", false)
        if (!isSyncAction && !autoSync) return

        val port = intent.getIntExtra("server_port", 0)
        val token = intent.getStringExtra("token")
        syncSeq += 1
        remoteSyncReq.value = RemoteSyncRequest(seq = syncSeq, port = port, token = token)
    }
}

@Composable
fun DriodShadowCompanionScreen(
    vm: MainViewModel = viewModel(),
    remoteSyncRequest: Any? = null,
) {
    val state by vm.uiState.collectAsStateWithLifecycle()
    val view = LocalView.current
    val haptics = remember(view) { HapticEngine(view) }
    val lastHandledSeq = remember { mutableIntStateOf(0) }

    LaunchedEffect(remoteSyncRequest) {
        val req = remoteSyncRequest as? MainActivity.RemoteSyncRequest ?: return@LaunchedEffect
        if (req.seq > lastHandledSeq.intValue) {
            lastHandledSeq.intValue = req.seq
            vm.handleRemoteSyncIntent(req.port, req.token)
        }
    }

    val permLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestMultiplePermissions(),
    ) {
        vm.refreshPermissionsAndCounts()
    }

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
    ) { innerPadding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .safeDrawingPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 18.dp, vertical = 16.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            HeroCard()

            Card(
                shape = RoundedCornerShape(18.dp),
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
            ) {
                Column(
                    modifier = Modifier.padding(16.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Text(
                        text = stringResource(R.string.server_section_title),
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.SemiBold,
                    )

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

            Card(
                shape = RoundedCornerShape(18.dp),
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
            ) {
                Column(
                    modifier = Modifier.padding(16.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = stringResource(R.string.categories_section_title),
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.SemiBold,
                        )
                        val missing = vm.missingPermissions()
                        if (missing.isNotEmpty()) {
                            OutlinedButton(
                                onClick = {
                                    haptics.tap()
                                    permLauncher.launch(missing)
                                },
                            ) {
                                Text(stringResource(R.string.btn_grant_permissions))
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
                }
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
                    StatusBox(
                        text = stringResource(R.string.sync_success, res.snapshotId, res.datasetsCount),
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
                    .height(52.dp),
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

            Surface(
                shape = RoundedCornerShape(14.dp),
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
            .padding(20.dp),
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(
                text = stringResource(R.string.hero_kicker),
                color = Color.White.copy(alpha = 0.8f),
                fontSize = 11.sp,
                letterSpacing = 1.6.sp,
                fontWeight = FontWeight.SemiBold,
            )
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
            modifier = Modifier.padding(12.dp),
        )
    }
}
