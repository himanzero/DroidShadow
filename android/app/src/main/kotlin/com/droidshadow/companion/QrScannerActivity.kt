package com.droidshadow.companion

import android.Manifest
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Bundle
import android.view.View
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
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
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.ClipOp
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import com.droidshadow.companion.ui.theme.DroidShadowTheme
import com.droidshadow.companion.ui.theme.PrismCobalt
import com.droidshadow.companion.ui.theme.PrismViolet
import com.google.zxing.BarcodeFormat
import com.journeyapps.barcodescanner.BarcodeCallback
import com.journeyapps.barcodescanner.DecoratedBarcodeView
import com.journeyapps.barcodescanner.DefaultDecoderFactory

/**
 * Modern portrait QR scanner for mTLS pairing URIs, replacing ZXing's legacy landscape CaptureActivity.
 */
class QrScannerActivity : ComponentActivity() {

    override fun attachBaseContext(newBase: Context) {
        super.attachBaseContext(LocaleHelper.wrap(newBase))
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent {
            DroidShadowTheme {
                QrScannerScreen(
                    onScanned = { text ->
                        setResult(
                            RESULT_OK,
                            Intent().putExtra(EXTRA_QR_CONTENT, text),
                        )
                        finish()
                    },
                    onCancel = {
                        setResult(RESULT_CANCELED)
                        finish()
                    },
                )
            }
        }
    }

    companion object {
        const val EXTRA_QR_CONTENT = "qr_content"
    }
}

@Composable
private fun QrScannerScreen(
    onScanned: (String) -> Unit,
    onCancel: () -> Unit,
) {
    val context = LocalContext.current
    var hasCameraPerm by remember {
        mutableStateOf(
            ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) ==
                PackageManager.PERMISSION_GRANTED,
        )
    }
    val permLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
    ) { granted ->
        hasCameraPerm = granted
    }

    LaunchedEffect(Unit) {
        if (!hasCameraPerm) {
            permLauncher.launch(Manifest.permission.CAMERA)
        }
    }

    var torchOn by remember { mutableStateOf(false) }
    var barcodeViewRef by remember { mutableStateOf<DecoratedBarcodeView?>(null) }
    var handled by remember { mutableStateOf(false) }

    DisposableEffect(barcodeViewRef, hasCameraPerm) {
        val view = barcodeViewRef
        if (view != null && hasCameraPerm) {
            view.resume()
        }
        onDispose {
            view?.pause()
        }
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(Color.Black),
    ) {
        if (hasCameraPerm) {
            AndroidView(
                modifier = Modifier.fillMaxSize(),
                factory = { ctx ->
                    DecoratedBarcodeView(ctx).apply {
                        barcodeView.decoderFactory = DefaultDecoderFactory(listOf(BarcodeFormat.QR_CODE))
                        viewFinder.visibility = View.GONE
                        statusView.visibility = View.GONE
                        decodeContinuous(
                            BarcodeCallback { result ->
                                val text = result?.text?.trim().orEmpty()
                                if (text.isNotEmpty() && !handled) {
                                    handled = true
                                    onScanned(text)
                                }
                            },
                        )
                        barcodeViewRef = this
                        resume()
                    }
                },
            )

            ScannerOverlay()
        } else {
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(32.dp),
                verticalArrangement = Arrangement.Center,
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Text(
                    text = stringResource(R.string.scanner_camera_needed),
                    color = Color.White,
                    style = MaterialTheme.typography.bodyLarge,
                    textAlign = TextAlign.Center,
                )
                Spacer(modifier = Modifier.height(16.dp))
                Button(
                    onClick = { permLauncher.launch(Manifest.permission.CAMERA) },
                    colors = ButtonDefaults.buttonColors(containerColor = PrismCobalt),
                ) {
                    Text(stringResource(R.string.btn_grant_permissions))
                }
            }
        }

        // Top bar
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .safeDrawingPadding()
                .padding(horizontal = 16.dp, vertical = 14.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Surface(
                shape = RoundedCornerShape(999.dp),
                color = Color.Black.copy(alpha = 0.52f),
            ) {
                OutlinedButton(
                    onClick = onCancel,
                    shape = RoundedCornerShape(999.dp),
                ) {
                    Text(
                        text = stringResource(R.string.scanner_close),
                        color = Color.White,
                    )
                }
            }
            if (hasCameraPerm) {
                Surface(
                    shape = RoundedCornerShape(999.dp),
                    color = if (torchOn) PrismCobalt.copy(alpha = 0.85f) else Color.Black.copy(alpha = 0.52f),
                ) {
                    OutlinedButton(
                        onClick = {
                            val next = !torchOn
                            torchOn = next
                            if (next) barcodeViewRef?.setTorchOn() else barcodeViewRef?.setTorchOff()
                        },
                        shape = RoundedCornerShape(999.dp),
                    ) {
                        Text(
                            text = stringResource(if (torchOn) R.string.scanner_torch_off else R.string.scanner_torch_on),
                            color = Color.White,
                        )
                    }
                }
            }
        }

        // Bottom prompt
        Column(
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .safeDrawingPadding()
                .padding(horizontal = 24.dp, vertical = 28.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Surface(
                shape = RoundedCornerShape(16.dp),
                color = Color.Black.copy(alpha = 0.62f),
            ) {
                Text(
                    text = stringResource(R.string.mtls_scan_prompt),
                    color = Color.White,
                    style = MaterialTheme.typography.bodyMedium,
                    fontWeight = FontWeight.Medium,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.padding(horizontal = 18.dp, vertical = 12.dp),
                )
            }
        }
    }
}

@Composable
private fun ScannerOverlay() {
    val infiniteTransition = rememberInfiniteTransition(label = "scanLine")
    val beamProgress by infiniteTransition.animateFloat(
        initialValue = 0f,
        targetValue = 1f,
        animationSpec = infiniteRepeatable(
            animation = tween(durationMillis = 2000, easing = LinearEasing),
            repeatMode = RepeatMode.Reverse,
        ),
        label = "beam",
    )

    Canvas(modifier = Modifier.fillMaxSize()) {
        val frameSize = size.minDimension * 0.66f
        val left = (size.width - frameSize) / 2f
        val top = (size.height - frameSize) / 2f - size.height * 0.04f
        val rect = Rect(left, top, left + frameSize, top + frameSize)
        val radius = CornerRadius(24.dp.toPx(), 24.dp.toPx())

        val holePath = Path().apply {
            addRoundRect(RoundRect(rect, radius))
        }
        clipPath(holePath, clipOp = ClipOp.Difference) {
            drawRect(Color.Black.copy(alpha = 0.56f))
        }

        // Corner brackets
        val stroke = 4.dp.toPx()
        val cornerLen = 28.dp.toPx()
        val accent = PrismCobalt

        // Top-Left
        drawLine(accent, Offset(left, top + cornerLen), Offset(left, top + 12f), stroke, StrokeCap.Round)
        drawLine(accent, Offset(left + 12f, top), Offset(left + cornerLen, top), stroke, StrokeCap.Round)
        // Top-Right
        drawLine(accent, Offset(rect.right - cornerLen, top), Offset(rect.right - 12f, top), stroke, StrokeCap.Round)
        drawLine(accent, Offset(rect.right, top + 12f), Offset(rect.right, top + cornerLen), stroke, StrokeCap.Round)
        // Bottom-Left
        drawLine(accent, Offset(left, rect.bottom - cornerLen), Offset(left, rect.bottom - 12f), stroke, StrokeCap.Round)
        drawLine(accent, Offset(left + 12f, rect.bottom), Offset(left + cornerLen, rect.bottom), stroke, StrokeCap.Round)
        // Bottom-Right
        drawLine(accent, Offset(rect.right - cornerLen, rect.bottom), Offset(rect.right - 12f, rect.bottom), stroke, StrokeCap.Round)
        drawLine(accent, Offset(rect.right, rect.bottom - 12f), Offset(rect.right, rect.bottom - cornerLen), stroke, StrokeCap.Round)

        // Animated scan beam
        val beamY = top + 18.dp.toPx() + (frameSize - 36.dp.toPx()) * beamProgress
        drawLine(
            brush = Brush.horizontalGradient(
                colors = listOf(Color.Transparent, PrismCobalt, PrismViolet, Color.Transparent),
                startX = left + 14.dp.toPx(),
                endX = rect.right - 14.dp.toPx(),
            ),
            start = Offset(left + 14.dp.toPx(), beamY),
            end = Offset(rect.right - 14.dp.toPx(), beamY),
            strokeWidth = 2.5.dp.toPx(),
            cap = StrokeCap.Round,
        )
    }
}
