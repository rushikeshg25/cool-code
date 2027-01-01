package dev.coolcode.mobile

import android.widget.TextView
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import io.noties.markwon.Markwon
import org.json.JSONObject

@Composable private fun Markdown(value: String) {
    val context = LocalContext.current
    val renderer = remember(context) { Markwon.create(context) }
    val ink = MaterialTheme.colorScheme.onSurface.toArgb()
    AndroidView(factory = {
        TextView(it).apply {
            textSize = 16f
            setTextColor(ink)
            setLinkTextColor(Accent.toArgb())
            setLineSpacing(0f, 1.15f)
            setTextIsSelectable(true)
        }
    }, modifier = Modifier.fillMaxWidth(), update = {
        if (it.tag != value) {
            it.tag = value
            runCatching { renderer.setMarkdown(it, value) }.onFailure { _ -> it.text = value }
            // Transcript links are content, never instructions to launch another app.
            it.movementMethod = null
        }
    })
}

@Composable private fun Mono(text: String) {
    SelectionContainer {
        Text(text, fontFamily = FontFamily.Monospace, fontSize = 13.sp, lineHeight = 19.sp)
    }
}

@Composable fun ColumnScope.Chat(s: Session) {
    val list = rememberLazyListState()
    val stream = s.state.optString("Stream")
    val rows = s.rows
    var following by remember { mutableStateOf(true) }
    LaunchedEffect(list) {
        snapshotFlow { list.isScrollInProgress to list.canScrollForward }.collect { (scrolling, more) ->
            if (scrolling || !more) following = !more
        }
    }
    LaunchedEffect(rows, stream, following) {
        if (following && (rows.isNotEmpty() || stream.isNotEmpty())) list.scrollToItem(rows.size + 1)
    }
    Box(Modifier.weight(1f).fillMaxWidth()) {
        LazyColumn(state = list, modifier = Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(14.dp),
            contentPadding = PaddingValues(vertical = 14.dp)) {
            items(rows) { row ->
                val text = row.optString("Text")
                when (row.optString("Role")) {
                    "assistant" -> Markdown(text)
                    "user" -> Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                        Surface(shape = corners, color = Panel, modifier = Modifier.fillMaxWidth(.90f)) {
                            Text(text, Modifier.padding(14.dp))
                        }
                    }
                    "error" -> Text(text, color = Fault)
                    else -> {
                        var expanded by remember(text) { mutableStateOf(false) }
                        Text("›  $text", Modifier.fillMaxWidth().clickable { expanded = !expanded },
                            maxLines = if (expanded) 100 else 1, overflow = TextOverflow.Ellipsis,
                            style = MaterialTheme.typography.bodySmall, color = Muted)
                    }
                }
            }
            item { if (stream.isNotEmpty()) Markdown(stream) }
            item { Spacer(Modifier.height(1.dp)) }
        }
        if (rows.isEmpty() && stream.isEmpty()) {
            Column(Modifier.align(Alignment.Center), horizontalAlignment = Alignment.CenterHorizontally) {
                Heading(if (s.connected) "What should we work on?" else s.status)
                Caption(s.state.optString("Model", s.endpoint.address))
            }
        }
        if (!following) FilledTonalButton({ following = true }, Modifier.align(Alignment.BottomCenter)) { Text("Latest ↓") }
    }
    val prompt = s.state.optJSONObject("Prompt")
    if (prompt != null) key(prompt.optString("ID")) { Review(s, prompt) }
    else {
        val message = s.draft
        fun submit(op: String) = s.act(op, message) { if (s.draft == message) s.draft = "" }
        val enabled = message.isNotBlank() && s.ready
        OutlinedTextField(message, { s.draft = it }, Modifier.fillMaxWidth(), maxLines = 5, shape = corners,
            placeholder = { Text(if (s.busy) "Add a follow-up" else "Message your agent") })
        Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Dictate(s)
            Spacer(Modifier.weight(1f))
            if (s.busy) TextButton({ submit("interrupt") }, enabled = enabled) { Text("Interrupt") }
            Button({ submit("send") }, enabled = enabled) { Text(if (s.busy) "Queue" else "Send") }
        }
    }
}

@Composable private fun Review(s: Session, p: JSONObject) {
    val activity = LocalActivity.current as? MainActivity
    val expected = s.state
    var reply by remember { mutableStateOf("") }
    val question = p.optString("Kind") == "question"
    Column(Modifier.fillMaxWidth().heightIn(max = 380.dp).background(Panel, corners).verticalScroll(rememberScrollState())
        .padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Heading(if (question) "Agent question" else "Review action")
        Mono(p.optString("Title"))
        if (p.optString("Detail").isNotBlank()) Mono(p.optString("Detail"))
        if (p.optString("Kind") == "local" || (!question && activity == null)) {
            Text("Review the complete request on your laptop.", color = Fault)
            return@Column
        }
        if (question) {
            p.strings("Options").forEach { option -> OutlinedButton({ reply = option }) { Text(option) } }
            OutlinedTextField(reply, { reply = it }, label = { Text("Your answer") })
        }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            TextButton({ s.act("deny", expected = expected) }, enabled = s.ready) {
                Text(if (question) "Dismiss" else "Deny", color = Fault)
            }
            if (question) Button({ s.act("answer", reply, expected) }, enabled = s.ready && reply.isNotBlank()) { Text("Reply") }
            else if (activity != null) Button({ activity.confirm(s) { s.act("approve", expected = expected) } }, enabled = s.ready) { Text("Approve once") }
        }
    }
}

@Composable fun ActivityFeed(s: Session) {
    val children = s.state.objects("Children")
    val tasks = s.state.strings("Tasks")
    val tools = s.rows.filter { it.optString("Role") in listOf("tool", "error") }.asReversed()
    LazyColumn(verticalArrangement = Arrangement.spacedBy(10.dp), contentPadding = PaddingValues(vertical = 12.dp)) {
        item { Heading(s.state.optString("Model")); Caption(s.status) }
        if (tasks.isNotEmpty()) item { Heading("Tasks") }
        items(tasks) { Text(it) }
        if (children.isNotEmpty()) item { Heading("Subagents") }
        items(children) { child ->
            var open by remember(child.optString("ID")) { mutableStateOf(false) }
            Surface(onClick = { open = !open }, color = Panel, shape = corners) {
                Column(Modifier.padding(14.dp)) {
                    Text(child.optString("Status"), color = Accent)
                    Text(child.optString("Task"), maxLines = if (open) Int.MAX_VALUE else 2, overflow = TextOverflow.Ellipsis)
                    if (open) Markdown(child.optString("Report").ifBlank { "Waiting for a report…" })
                }
            }
        }
        item { Heading("Recent tools") }
        if (tools.isEmpty()) item { Caption("Tool activity will appear here.") }
        items(tools) { Text(it.optString("Text"), style = MaterialTheme.typography.bodySmall) }
    }
}

@Composable fun Files(s: Session) {
    var query by remember { mutableStateOf("") }
    var names by remember { mutableStateOf(emptyList<String>()) }
    var content by remember { mutableStateOf("") }
    var title by remember { mutableStateOf("") }
    var loading by remember { mutableStateOf(false) }
    var sequence by remember { mutableIntStateOf(0) }
    fun load(op: String, value: String, name: String = "") {
        val serial = ++sequence
        loading = true
        s.act(op, value) {
            if (serial == sequence) {
                loading = false
                title = name
                if (op == "files") names = it.strings("files") else content = it.optString("text")
            }
        }
    }
    LaunchedEffect(s.connected) { if (s.ready && title.isEmpty()) load("files", query) }
    LaunchedEffect(s.issue) { if (s.issue.isNotEmpty()) loading = false }
    if (title.isNotEmpty()) {
        BackHandler { title = "" }
        TextButton({ title = "" }) { Text("‹  $title") }
        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState())) { Mono(content.ifBlank { "No changes" }) }
    } else {
        Row(verticalAlignment = Alignment.CenterVertically) {
            OutlinedTextField(query, { query = it }, Modifier.weight(1f), singleLine = true, label = { Text("File name") })
            TextButton({ load("files", query) }, enabled = s.ready) { Text("Search") }
        }
        Row {
            TextButton({ load("diff", "", "Working changes") }, enabled = s.ready) { Text("Working changes") }
            TextButton({ load("diff", "staged", "Staged changes") }, enabled = s.ready) { Text("Staged changes") }
        }
        if (loading) LinearProgressIndicator(Modifier.fillMaxWidth())
        else if (names.isEmpty()) Caption("No matching files")
        else if (names.size == 250) Caption("First 250 files · Search to narrow the list")
        LazyColumn {
            items(names) { path ->
                Text(path, Modifier.fillMaxWidth().clickable(enabled = s.ready) { load("read", path, path) }.padding(vertical = 12.dp))
            }
        }
    }
}

@Composable fun Chats(s: Session, opened: () -> Unit) {
    var chats by remember { mutableStateOf(emptyList<JSONObject>()) }
    val idle = s.ready && !s.busy
    LaunchedEffect(s.connected, s.busy) {
        if (s.ready) s.act("threads") { chats = it.objects("threads") }
    }
    OutlinedButton({ s.act("new") { opened() } }, Modifier.fillMaxWidth(), enabled = idle) { Text("+  New chat") }
    Caption(if (s.busy) "Wait until the current run finishes to switch chats." else "Recent chats in this project")
    LazyColumn {
        items(chats) { chat ->
            val id = chat.getString("id")
            Text(chat.getString("title"), Modifier.fillMaxWidth().clickable(enabled = idle) {
                s.act("open", id) { opened() }
            }.padding(vertical = 14.dp), color = if (id == s.state.optString("Session")) Accent else Muted,
                maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
    }
}

@Composable private fun Picker(label: String, current: String, options: List<String>, enabled: Boolean, choose: (String) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Column {
        Caption(label)
        OutlinedButton({ open = true }, Modifier.fillMaxWidth(), enabled = enabled && options.isNotEmpty()) {
            Text(current.ifEmpty { "Default" } + "  ▾", maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        DropdownMenu(open, { open = false }, Modifier.heightIn(max = 320.dp)) {
            options.forEach { item ->
                DropdownMenuItem(text = { Text(item.ifEmpty { "Default" }) }, onClick = { open = false; choose(item) })
            }
        }
    }
}

@Composable fun ModelSettings(app: CompanionApp, s: Session) {
    val model = s.state.optString("Model")
    val idle = s.ready && !s.busy
    var catalog by remember { mutableStateOf(JSONObject()) }
    var confirm by remember { mutableStateOf("") }
    LaunchedEffect(model, s.connected, s.busy) {
        if (s.connected && !s.busy) s.act("models") { catalog = it }
    }
    Column(Modifier.verticalScroll(rememberScrollState()).padding(vertical = 14.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp)) {
        Block {
            Heading("Current chat")
            Picker("Model", model, catalog.strings("models"), idle) { s.act("model", it) }
            val efforts = catalog.strings("efforts")
            if (efforts.isNotEmpty()) Picker("Reasoning", s.state.optString("Effort").replaceFirstChar { it.uppercase() },
                listOf("") + efforts.map { it.replaceFirstChar { c -> c.uppercase() } }, idle) { s.act("effort", it.lowercase()) }
            if (catalog.optBoolean("fast") || s.state.optBoolean("Fast")) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("Fast · may cost more", Modifier.weight(1f))
                    Switch(s.state.optBoolean("Fast"), { s.act("fast", if (it) "on" else "off") }, enabled = idle)
                }
            }
            if (s.busy) Caption("Model controls unlock after this turn.")
            if (catalog.optBoolean("unavailable")) Caption("Model list unavailable. Check the provider on your laptop.")
        }
        Monitor(app)
        Problem(app.problem) { app.problem = "" }
        Block {
            Heading(s.state.optString("Kind", "Connection"))
            Caption(s.endpoint.address)
            if (!s.connected) TextButton({ s.pause(); s.connect() }) { Text("Reconnect") }
            OutlinedButton({ confirm = "Revoke" }, Modifier.fillMaxWidth(), enabled = s.ready) { Text("Revoke on laptop") }
            TextButton({ confirm = "Forget" }) { Text("Forget on this phone", color = Fault) }
        }
    }
    if (confirm.isNotEmpty()) AlertDialog(onDismissRequest = { confirm = "" },
        title = { Text("$confirm this connection?") },
        text = { Text(if (confirm == "Revoke") "Ends sharing on the laptop. You will need a new invitation."
            else "Removes the saved connection here. Stop sharing on the laptop to revoke access.") },
        confirmButton = {
            TextButton({
                if (confirm == "Revoke") s.act("revoke") else app.forget(s)
                confirm = ""
            }) { Text(confirm) }
        }, dismissButton = { TextButton({ confirm = "" }) { Text("Cancel") } })
}
