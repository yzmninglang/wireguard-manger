package top.ninglang.wgmanager.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.QrCode2
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.ninglang.wgmanager.Account
import top.ninglang.wgmanager.AppViewModel
import top.ninglang.wgmanager.Event

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AccountDetailScreen(vm: AppViewModel, account: Account) {
    var showEdit by remember { mutableStateOf(false) }
    var showDelete by remember { mutableStateOf(false) }
    var showExpiry by remember { mutableStateOf(false) }
    var showConfig by remember { mutableStateOf(false) }
    var showQr by remember { mutableStateOf(false) }

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            TopAppBar(
                title = {
                    Text(
                        account.name,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        fontWeight = FontWeight.SemiBold,
                    )
                },
                navigationIcon = {
                    IconButton(onClick = { vm.selectAccount(null) }) {
                        Icon(Icons.AutoMirrored.Outlined.ArrowBack, contentDescription = "返回")
                    }
                },
                actions = {
                    IconButton(onClick = { showEdit = true }) {
                        Icon(Icons.Outlined.Edit, contentDescription = "编辑")
                    }
                    IconButton(onClick = { showDelete = true }) {
                        Icon(
                            Icons.Outlined.Delete,
                            contentDescription = "删除",
                            tint = MaterialTheme.colorScheme.error,
                        )
                    }
                },
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = MaterialTheme.colorScheme.background,
                ),
            )
        },
    ) { padding ->
        LazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding),
            contentPadding = PaddingValues(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            item {
                Card(
                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                    shape = RoundedCornerShape(18.dp),
                ) {
                    Column(Modifier.padding(16.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            StatusBadge(account.status)
                            Spacer(Modifier.width(10.dp))
                            if (account.applied) {
                                Text(
                                    "运行配置中",
                                    fontSize = 11.sp,
                                    color = Green,
                                )
                            }
                        }
                        Spacer(Modifier.height(10.dp))
                        Text(
                            buildString {
                                append(account.ipv4)
                                account.ipv6?.takeIf { it.isNotBlank() }?.let {
                                    append("  ·  ")
                                    append(it)
                                }
                            },
                            fontFamily = FontFamily.Monospace,
                            fontSize = 14.sp,
                        )
                        if (account.email.isNotBlank() || account.note.isNotBlank()) {
                            Spacer(Modifier.height(6.dp))
                            Text(
                                listOf(account.email, account.note).filter { it.isNotBlank() }.joinToString(" · "),
                                fontSize = 12.sp,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
            }

            item {
                SectionCard("连接信息") {
                    InfoRow("IPv4", account.ipv4, mono = true)
                    InfoRow("IPv6", account.ipv6 ?: "—", mono = true)
                    account.extraAllowedIPs?.takeIf { it.isNotEmpty() }?.let {
                        InfoRow("额外网段", it.joinToString(", "), mono = true)
                    }
                    InfoRow("公钥", account.publicKey, mono = true)
                    InfoRow("当前端点", account.endpoint.ifBlank { "—" }, mono = true)
                    InfoRow("最近握手", "${relativeTime(account.lastHandshake)} · ${formatDate(account.lastHandshake)}")
                    InfoRow("创建时间", formatDate(account.createdAt))
                    if (account.imported) {
                        InfoRow("来源", "旧配置导入")
                    }
                }
            }

            item {
                SectionCard("流量") {
                    if (account.quotaBytes > 0) {
                        val fraction = (account.usedBytes.toFloat() / account.quotaBytes).coerceIn(0f, 1f)
                        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                            Text(
                                "${formatBytes(account.usedBytes)} / ${formatBytes(account.quotaBytes)}",
                                modifier = Modifier.weight(1f),
                                fontSize = 14.sp,
                                fontWeight = FontWeight.Medium,
                            )
                            Text("${(fraction * 100).toInt()}%", fontSize = 12.sp)
                        }
                        Spacer(Modifier.height(8.dp))
                        LinearProgressIndicator(
                            progress = { fraction },
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(8.dp)
                                .clip(CircleShape),
                            color = if (fraction >= 1f) Red else MaterialTheme.colorScheme.primary,
                            trackColor = MaterialTheme.colorScheme.surfaceVariant,
                            drawStopIndicator = {},
                        )
                        Spacer(Modifier.height(10.dp))
                        OutlinedButton(
                            onClick = { vm.resetTraffic(account.id) },
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Icon(Icons.Outlined.Refresh, contentDescription = null, modifier = Modifier.size(16.dp))
                            Spacer(Modifier.width(6.dp))
                            Text("重置已用流量")
                        }
                    } else {
                        InfoRow("已用额度", "不限")
                        InfoRow("本次下行", formatBytes(account.rx))
                        InfoRow("本次上行", formatBytes(account.tx))
                    }
                    InfoRow("限速", ratesText(account))
                }
            }

            item {
                SectionCard("有效期") {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(
                                expiryText(account),
                                fontSize = 15.sp,
                                fontWeight = FontWeight.Medium,
                                color = if (account.status == "expired") Red else MaterialTheme.colorScheme.onSurface,
                            )
                            Text(
                                account.expiresAt?.let { formatDate(it) } ?: "永久有效",
                                fontSize = 12.sp,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        OutlinedButton(onClick = { showExpiry = true }) {
                            Icon(Icons.Outlined.Schedule, contentDescription = null, modifier = Modifier.size(16.dp))
                            Spacer(Modifier.width(6.dp))
                            Text("续期")
                        }
                    }
                }
            }

            item {
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Button(
                        onClick = { showConfig = true },
                        modifier = Modifier.weight(1f),
                    ) {
                        Icon(Icons.Outlined.Visibility, contentDescription = null, modifier = Modifier.size(18.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("查看配置")
                    }
                    OutlinedButton(
                        onClick = { showQr = true },
                        modifier = Modifier.weight(1f),
                    ) {
                        Icon(Icons.Outlined.QrCode2, contentDescription = null, modifier = Modifier.size(18.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("二维码")
                    }
                }
            }

            item {
                OutlinedButton(
                    onClick = { vm.setFrozen(account.id, !account.manualFrozen) },
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(if (account.manualFrozen) "解除冻结" else "冻结账户")
                }
            }

            item {
                SectionCard("最近连接") {
                    val events = account.events.orEmpty().asReversed().take(20)
                    if (events.isEmpty()) {
                        Text(
                            "暂无事件",
                            fontSize = 13.sp,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    } else {
                        events.forEachIndexed { index, event ->
                            EventRow(event)
                            if (index != events.lastIndex) {
                                HorizontalDivider(
                                    modifier = Modifier.padding(vertical = 8.dp),
                                    color = MaterialTheme.colorScheme.outline.copy(alpha = 0.3f),
                                )
                            }
                        }
                    }
                }
            }
        }
    }

    if (showEdit) {
        AccountEditorDialog(
            account = account,
            onDismiss = { showEdit = false },
            onSubmit = { draft ->
                vm.updateAccount(account.id, draft) { showEdit = false }
            },
        )
    }
    if (showDelete) {
        DeleteAccountDialog(
            account = account,
            onDismiss = { showDelete = false },
            onConfirm = {
                vm.deleteAccount(account.id) {
                    showDelete = false
                    vm.selectAccount(null)
                }
            },
        )
    }
    if (showExpiry) {
        ExpiryDialog(
            account = account,
            onDismiss = { showExpiry = false },
            onConfirm = { mode, amount, unit ->
                vm.renew(account.id, mode, amount, unit) { showExpiry = false }
            },
        )
    }
    if (showConfig) {
        ConfigDialog(vm, account, onDismiss = { showConfig = false })
    }
    if (showQr) {
        QrDialog(vm, account, onDismiss = { showQr = false })
    }
}

private fun eventLabel(kind: String): String = when (kind) {
    "create" -> "创建"
    "online" -> "上线"
    "offline" -> "离线"
    "endpoint" -> "端点变更"
    "freeze" -> "冻结"
    "unfreeze" -> "解冻"
    "renew" -> "续期"
    "quota" -> "流量超限"
    "traffic" -> "流量"
    "edit" -> "修改"
    else -> kind
}

@Composable
private fun EventRow(event: Event) {
    Row(verticalAlignment = Alignment.Top) {
        Box(
            Modifier
                .padding(top = 5.dp)
                .size(7.dp)
                .background(MaterialTheme.colorScheme.primary, CircleShape)
        )
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f)) {
            Text(
                event.detail?.takeIf { it.isNotBlank() } ?: eventLabel(event.kind),
                fontSize = 13.sp,
            )
            Text(
                "${eventLabel(event.kind)} · ${relativeTime(event.at)}",
                fontSize = 11.sp,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Text(
            formatDate(event.at),
            fontSize = 10.sp,
            color = MaterialTheme.colorScheme.outline,
        )
    }
}
