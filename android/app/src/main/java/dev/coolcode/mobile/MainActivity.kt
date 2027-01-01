package dev.coolcode.mobile

import android.Manifest
import android.app.NotificationManager
import android.content.Intent
import android.hardware.biometrics.BiometricManager.Authenticators.*
import android.hardware.biometrics.BiometricPrompt
import android.os.Build
import android.os.Bundle
import android.os.CancellationSignal
import android.speech.RecognizerIntent
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions

val Accent = Color(0xFF72E3D0)
val Muted = Color(0xFFA5B4BD)
val Panel = Color(0xFF172128)
val Ink = Color(0xFF0B1015)
val Fault = Color(0xFFFFB3AA)
val corners = RoundedCornerShape(18.dp)

class MainActivity : ComponentActivity() {
    private val app get() = application as CompanionApp
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (applicationInfo.flags and android.content.pm.ApplicationInfo.FLAG_DEBUGGABLE == 0) window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        setContent {
            MaterialTheme(colorScheme = darkColorScheme(
                primary = Accent, onPrimary = Ink, background = Ink, surface = Ink,
                surfaceContainer = Panel, onSurface = Color(0xFFE8EFF3), outline = Color(0xFF475860)
            )) {
                Surface(Modifier.fillMaxSize()) {
                    Column(Modifier.windowInsetsPadding(WindowInsets.safeDrawing).imePadding().padding(horizontal = 16.dp)) {
                        val selected = app.selected
                        if (selected == null) Dashboard(app)
                        else key(selected) { Workspace(app, selected) }
                    }
                }
            }
        }
    }
    override fun onStart() {
        super.onStart()
        app.visible = true
        app.updateConnections()
    }
    override fun onStop() {
        app.visible = false
        app.updateConnections()
        super.onStop()
    }

    fun confirm(session: Session, accept: () -> Unit) {
        BiometricPrompt.Builder(this)
            .setTitle("Approve this action once?")
            .setSubtitle(session.project)
            .setAllowedAuthenticators(BIOMETRIC_STRONG or DEVICE_CREDENTIAL).build()
            .authenticate(CancellationSignal(), mainExecutor, object : BiometricPrompt.AuthenticationCallback() {
                override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                    if (app.selected === session && session.ready) accept()
                }
                override fun onAuthenticationError(code: Int, message: CharSequence) {
                    session.issue = "Approval withheld. $message"
                }
            })
    }
}

@Composable fun Caption(text: String) = Text(text, color = Muted, style = MaterialTheme.typography.bodySmall)
@Composable fun Heading(text: String) = Text(text, fontWeight = FontWeight.SemiBold, style = MaterialTheme.typography.titleMedium)
@Composable fun Problem(text: String, dismiss: () -> Unit) {
    if (text.isNotEmpty()) Row(verticalAlignment = Alignment.CenterVertically) {
        Text(text, Modifier.weight(1f), style = MaterialTheme.typography.bodySmall, color = Fault, maxLines = 4)
        TextButton(onClick = dismiss) { Text("Dismiss") }
    }
}
@Composable fun Block(content: @Composable ColumnScope.() -> Unit) {
    Column(Modifier.fillMaxWidth().background(Panel, corners).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp), content = content)
}

@Composable private fun Dashboard(app: CompanionApp) {
    var code by remember { mutableStateOf("") }
    var adding by remember { mutableStateOf(false) }
    val scan = rememberLauncherForActivityResult(ScanContract()) {
        it.contents?.let { value -> app.pair(value) }
    }
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(vertical = 20.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Image(painterResource(R.drawable.icon), null, Modifier.size(40.dp))
            Spacer(Modifier.width(10.dp))
            Heading(app.getString(R.string.app_name))
        }
        Text(if (app.sessions.isEmpty()) "Connect your laptop" else "Your projects",
            style = MaterialTheme.typography.headlineMedium, fontWeight = FontWeight.SemiBold)
        Problem(app.problem) { app.problem = "" }
        app.sessions.forEach { session ->
            Surface(onClick = { app.selected = session }, shape = corners, color = Panel) {
                Row(Modifier.fillMaxWidth().padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Heading(session.project)
                        if (session.state.has("Kind")) Caption(session.state.optString("Kind") + "  ·  " + session.endpoint.address)
                        Text(session.status, color = if (session.connected) Accent else Muted,
                            maxLines = 2, overflow = TextOverflow.Ellipsis)
                        val children = session.state.objects("Children")
                        if (children.isNotEmpty()) Caption("Subagents  ·  " + children.size)
                    }
                    Text("›", style = MaterialTheme.typography.headlineMedium, color = Muted)
                }
            }
        }
        if (app.sessions.isEmpty() || adding) {
            Block {
                Heading("Pair a project")
                Text("In the project folder, run the command below with your laptop’s Wi-Fi or Tailscale IP.")
                androidx.compose.foundation.text.selection.SelectionContainer {
                    Text("cool-code mobile --listen IP:7443", fontFamily = androidx.compose.ui.text.font.FontFamily.Monospace, color = Accent)
                }
                Caption("Pair only with a laptop you trust. This phone will be able to run agents and review files in that project.")
                Button(onClick = {
                    scan.launch(ScanOptions().setDesiredBarcodeFormats(ScanOptions.QR_CODE)
                        .setBeepEnabled(false).setOrientationLocked(false).setPrompt("Scan the laptop invitation"))
                }, Modifier.fillMaxWidth(), enabled = !app.pairing) { Text("Scan QR code") }
                OutlinedTextField(code, { code = it.take(320) }, Modifier.fillMaxWidth(), singleLine = true,
                    visualTransformation = PasswordVisualTransformation(), label = { Text("Or paste invitation") })
                OutlinedButton(onClick = { app.pair(code); code = "" }, Modifier.fillMaxWidth(),
                    enabled = !app.pairing && code.isNotBlank()) { Text(if (app.pairing) "Pairing…" else "Connect") }
            }
            Caption("The invitation expires after five minutes. Keep your laptop awake while the agent runs.")
        }
        if (app.sessions.isNotEmpty()) {
            TextButton(onClick = { adding = !adding }) { Text(if (adding) "Cancel" else "+  Pair another project") }
            Monitor(app)
        }
    }
}

@Composable fun Monitor(app: CompanionApp) {
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        if (it) LiveService.watch(app, true) else app.problem = "Allow notifications to monitor agents in the background."
    }
    Row(verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f).padding(end = 12.dp)) {
            Heading("Background alerts")
            Caption("Keep connections active for approvals, failures and completed tasks.")
        }
        Switch(checked = app.watching, onCheckedChange = {
            if (it && Build.VERSION.SDK_INT >= 33 && !app.getSystemService(NotificationManager::class.java).areNotificationsEnabled()) {
                permission.launch(Manifest.permission.POST_NOTIFICATIONS)
            } else LiveService.watch(app, it)
        })
    }
}

@Composable fun Dictate(session: Session) {
    val chat = session.state.optString("Session")
    var target by remember { mutableStateOf("") }
    val voice = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
        val text = result.data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()
        if (!text.isNullOrBlank() && target == session.state.optString("Session")) {
            session.draft = (session.draft.trimEnd() + " " + text).trimStart()
        }
    }
    var asking by remember { mutableStateOf(false) }
    TextButton(onClick = { asking = true }) { Text("Dictate") }
    if (asking) AlertDialog(onDismissRequest = { asking = false }, title = { Text("Dictate a message") },
        text = { Text("Android’s speech service may process audio online. Review the draft before sending.") },
        dismissButton = { TextButton({ asking = false }) { Text("Cancel") } },
        confirmButton = {
            TextButton({
                asking = false
                target = chat
                runCatching {
                    voice.launch(Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
                        .putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
                        .putExtra(RecognizerIntent.EXTRA_PREFER_OFFLINE, true))
                }.onFailure { session.issue = "No compatible Android speech recognizer is installed." }
            }) { Text("Continue") }
        })
}

@Composable private fun ColumnScope.Workspace(app: CompanionApp, session: Session) {
    var tab by remember { mutableIntStateOf(0) }
    val tabs = listOf("Chat", "Activity", "Files", "Chats", "Model")
    BackHandler { if (tab == 0) app.selected = null else tab = 0 }
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.heightIn(min = 66.dp)) {
        TextButton({ app.selected = null }, contentPadding = PaddingValues(4.dp), modifier = Modifier.width(44.dp)) { Text("‹", style = MaterialTheme.typography.headlineMedium) }
        Column(Modifier.weight(1f)) {
            Text(session.project, maxLines = 1, overflow = TextOverflow.Ellipsis, fontWeight = FontWeight.SemiBold)
            Text(session.status, style = MaterialTheme.typography.bodySmall, maxLines = 1,
                overflow = TextOverflow.Ellipsis, color = if (session.connected) Accent else Muted)
        }
        if (session.busy) TextButton({ session.act("stop") }, enabled = session.ready) { Text("Stop", color = Fault) }
    }
    Row(Modifier.fillMaxWidth()) {
        tabs.forEachIndexed { index, title ->
            Column(Modifier.weight(1f).clickable { tab = index }.heightIn(min = 44.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                Text(title, Modifier.padding(vertical = 10.dp), color = if (tab == index) Accent else Muted,
                    style = MaterialTheme.typography.labelMedium, maxLines = 1)
                if (tab == index) HorizontalDivider(color = Accent, thickness = 2.dp)
            }
        }
    }
    Problem(session.issue) { session.issue = "" }
    if (tab != 0 && session.state.hasPrompt()) {
        TextButton({ tab = 0 }) { Text("Review pending request →") }
    }
    key(session.state.optString("Session")) {
        when (tab) {
            0 -> Chat(session)
            1 -> ActivityFeed(session)
            2 -> Files(session)
            3 -> Chats(session) { tab = 0 }
            4 -> ModelSettings(app, session)
        }
    }
}
