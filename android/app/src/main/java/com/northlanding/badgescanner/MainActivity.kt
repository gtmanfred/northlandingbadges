package com.northlanding.badgescanner

import android.Manifest
import android.content.SharedPreferences
import android.content.pm.PackageManager
import android.os.Bundle
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.CameraSelector
import androidx.camera.core.ExperimentalGetImage
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import com.google.mlkit.vision.barcode.BarcodeScannerOptions
import com.google.mlkit.vision.barcode.BarcodeScanning
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.common.InputImage

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // The gate phone should not lock between members.
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        val prefs = getSharedPreferences("scanner", MODE_PRIVATE)
        setContent { ScannerRoot(prefs) }
    }
}

private const val PREF_TARGET = "target"
private const val DEV_TAPS = 7

/**
 * Holds the chosen server. Production unless developer mode picked a review app;
 * the choice is remembered, and a banner stays on screen while it is not production.
 */
@Composable
private fun ScannerRoot(prefs: SharedPreferences) {
    var target by remember { mutableStateOf(parseServerTarget(prefs.getString(PREF_TARGET, null))) }
    var showDeveloper by remember { mutableStateOf(false) }

    val client = remember(target) { HttpVerifyClient(target.baseUrl(BuildConfig.API_BASE_URL)) }
    // Wake the scaled-to-zero server while the attendant is still getting set up.
    LaunchedEffect(client) { client.warmUp() }

    Box(Modifier.fillMaxSize()) {
        ScannerScreen(client)

        target.label()?.let { label ->
            Text(
                "DEV SERVER: $label",
                color = Color.Black,
                fontWeight = FontWeight.Bold,
                textAlign = TextAlign.Center,
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .windowInsetsPadding(WindowInsets.statusBars)
                    .fillMaxWidth()
                    .background(Orange)
                    .padding(4.dp),
            )
        }

        // Hidden switch: tap the top right corner seven times.
        var taps by remember { mutableIntStateOf(0) }
        Box(
            Modifier.align(Alignment.TopEnd).windowInsetsPadding(WindowInsets.statusBars).size(72.dp).clickable(
                interactionSource = remember { MutableInteractionSource() },
                indication = null,
            ) {
                taps += 1
                if (taps >= DEV_TAPS) {
                    taps = 0
                    showDeveloper = true
                }
            },
        )
    }

    if (showDeveloper) {
        DeveloperDialog(
            current = target,
            onSelect = {
                target = it
                prefs.edit().putString(PREF_TARGET, it.serialize()).apply()
                showDeveloper = false
            },
            onDismiss = { showDeveloper = false },
        )
    }
}

@Composable
private fun DeveloperDialog(current: ServerTarget, onSelect: (ServerTarget) -> Unit, onDismiss: () -> Unit) {
    var text by remember { mutableStateOf((current as? ServerTarget.ReviewApp)?.pullRequest?.toString().orEmpty()) }
    val number = parsePullRequestNumber(text)
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Developer mode") },
        text = {
            Column {
                Text("Check badges against a pull request's review app instead of production.")
                OutlinedTextField(
                    value = text,
                    onValueChange = { text = it },
                    label = { Text("Pull request number") },
                    singleLine = true,
                    isError = text.isNotEmpty() && number == null,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    modifier = Modifier.padding(top = 12.dp),
                )
            }
        },
        confirmButton = {
            TextButton(enabled = number != null, onClick = { number?.let { onSelect(ServerTarget.ReviewApp(it)) } }) {
                Text("Use PR app")
            }
        },
        dismissButton = {
            TextButton(onClick = { onSelect(ServerTarget.Production) }) { Text("Use production") }
        },
    )
}

private val Green = Color(0xFF1B8A3A)
private val Red = Color(0xFFC62828)
private val Grey = Color(0xFF455A64)
private val Orange = Color(0xFFFFA000)

@Composable
private fun ScannerScreen(client: VerifyClient) {
    val scope = rememberCoroutineScope()
    val controller = remember(client) { ScanController(client, scope) }
    val state by controller.state.collectAsState()

    val context = LocalContext.current
    var granted by remember {
        mutableStateOf(
            ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) ==
                PackageManager.PERMISSION_GRANTED,
        )
    }
    val permissionLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        granted = it
    }
    LaunchedEffect(Unit) {
        if (!granted) permissionLauncher.launch(Manifest.permission.CAMERA)
    }

    Box(Modifier.fillMaxSize().background(Color.Black)) {
        if (granted) {
            CameraPreview(onCode = controller::onScanned)
        } else {
            Message("Camera permission is needed to scan badges.", Grey)
        }

        when (val s = state) {
            ScanState.Scanning -> Unit
            ScanState.Checking -> Overlay(Grey, "Checking…", null, onTap = null)
            is ScanState.Valid -> Overlay(Green, "VALID", s.name, onTap = controller::reset)
            ScanState.Invalid -> Overlay(Red, "INVALID", null, onTap = controller::reset)
            ScanState.Error -> Overlay(Grey, "Can't reach server", "Tap to scan again", onTap = controller::reset)
        }
    }
}

@Composable
private fun Overlay(color: Color, headline: String, detail: String?, onTap: (() -> Unit)?) {
    val base = Modifier.fillMaxSize().background(color)
    Column(
        modifier = if (onTap != null) base.clickable { onTap() } else base,
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = androidx.compose.foundation.layout.Arrangement.Center,
    ) {
        Text(headline, color = Color.White, fontSize = 40.sp, fontWeight = FontWeight.Bold, textAlign = TextAlign.Center)
        if (detail != null) {
            Text(
                detail,
                color = Color.White,
                fontSize = 32.sp,
                textAlign = TextAlign.Center,
                modifier = Modifier.padding(top = 16.dp, start = 24.dp, end = 24.dp),
            )
        }
    }
}

@Composable
private fun Message(text: String, background: Color) {
    Box(Modifier.fillMaxSize().background(background), contentAlignment = Alignment.Center) {
        Text(text, color = Color.White, fontSize = 20.sp, textAlign = TextAlign.Center, modifier = Modifier.padding(24.dp))
    }
}

@androidx.annotation.OptIn(ExperimentalGetImage::class)
@Composable
private fun CameraPreview(onCode: (String) -> Unit) {
    val lifecycleOwner = LocalLifecycleOwner.current
    val currentOnCode by rememberUpdatedState(onCode)

    AndroidView(
        modifier = Modifier.fillMaxSize(),
        factory = { ctx ->
            val previewView = PreviewView(ctx)
            val providerFuture = ProcessCameraProvider.getInstance(ctx)
            providerFuture.addListener({
                val provider = providerFuture.get()
                val preview = Preview.Builder().build().also { it.setSurfaceProvider(previewView.surfaceProvider) }

                val scanner = BarcodeScanning.getClient(
                    BarcodeScannerOptions.Builder().setBarcodeFormats(Barcode.FORMAT_QR_CODE).build(),
                )
                val analysis = ImageAnalysis.Builder()
                    .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                    .build()
                analysis.setAnalyzer(ContextCompat.getMainExecutor(ctx)) { proxy ->
                    val mediaImage = proxy.image
                    if (mediaImage == null) {
                        proxy.close()
                        return@setAnalyzer
                    }
                    val image = InputImage.fromMediaImage(mediaImage, proxy.imageInfo.rotationDegrees)
                    scanner.process(image)
                        .addOnSuccessListener { codes ->
                            codes.firstNotNullOfOrNull { it.rawValue }?.let { currentOnCode(it) }
                        }
                        .addOnCompleteListener { proxy.close() }
                }

                provider.unbindAll()
                provider.bindToLifecycle(lifecycleOwner, CameraSelector.DEFAULT_BACK_CAMERA, preview, analysis)
            }, ContextCompat.getMainExecutor(ctx))
            previewView
        },
    )
}
