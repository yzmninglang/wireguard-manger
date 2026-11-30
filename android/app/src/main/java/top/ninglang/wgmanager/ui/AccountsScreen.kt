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
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Logout
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.ninglang.wgmanager.Account
import top.ninglang.wgmanager.AppViewModel

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AccountsScreen(vm: AppViewModel) {
    val ui = vm.ui
    val state = ui.state
    var query by remember { mutableStateOf("") }
    var showAdd by remember { mutableStateOf(false) }
    var editAccount by remember { mutableStateOf<Account?>(null) }
    var deleteAccount by remember { mutableStateOf<Account?>(null) }
    var menuOpen by remember { mutableStateOf(false) }

    val accounts = state?.accounts.orEmpty().filter {
        query.isBlank() ||
            it.name.contains(query, true) ||
            it.ipv4.contains(query, true) ||
            (it.ipv6 ?: "").contains(query, true) ||
            it.publicKey.contains(query, true)
    }

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            TopAppBar(
                title = {
                    Column {
                        Text("WG Manager", fontWeight = FontWeight.Bold)
                        val s = state?.server
                        if (s != null) {
                            Text(
                                buildString {
                                    append(s.iface)
                                    s.addresses?.firstOrNull { !it.contains(':') }?.let {
                                        append(" · ")
                                        append(it)
                                    }
                                    append(" · v")
                                    append(s.version)
                                },
                                fontSize = 11.sp,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                },
                actions = {
                    IconButton(onClick = { vm.refresh(showSpinner = true) }) {
                        Icon(Icons.Outlined.Refresh, contentDescription = "刷新")
                    }
                    IconButton(onClick = vm::openSettings) {
                        Icon(Icons.Outlined.Settings, contentDescription = "设置")
                    }
                    Box {
                        IconButton(onClick = { menuOpen = true }) {
                            Icon(Icons.Outlined.MoreVert, contentDescription = "更多")
                        }
                        DropdownMenu(expanded = menuOpen, onDismissRequest = { menuOpen = false }) {
                            DropdownMenuItem(
                                text = { Text("服务器设置") },
                                leadingIcon = { Icon(Icons.Outlined.Settings, contentDescription = null) },
                                onClick = {
                                    menuOpen = false
                                    vm.openSettings()
                                },
                            )
                            DropdownMenuItem(
                                text = { Text("退出登录") },
                                leadingIcon = { Icon(Icons.Outlined.Logout, contentDescription = null) },
                                onClick = {
                                    menuOpen = false
                                    vm.logout()
                                },
                            )
                        }
                    }
                },
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = MaterialTheme.colorScheme.background,
                ),
            )
        },
        floatingActionButton = {
            ExtendedFloatingActionButton(
                onClick = { showAdd = true },
                icon = { Icon(Icons.Filled.Add, contentDescription = null) },
                text = { Text("添加账户") },
                containerColor = MaterialTheme.colorScheme.primary,
                contentColor = MaterialTheme.colorScheme.onPrimary,
            )
        },
    ) { padding ->
        if (state == null) {
            Box(
                Modifier
                    .fillMaxSize()
                    .padding(padding),
                contentAlignment = Alignment.Center,
            ) {
                CircularProgressIndicator()
            }
            return@Scaffold
        }

        LazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 4.dp, bottom = 96.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            if (ui.needsPasswordChange) {
                item {
                    NoticeCard(
                        text = "仍在使用初始密码，请到「设置」中修改。",
                        color = Amber,
                        icon = Icons.Outlined.WarningAmber,
                    )
                }
            }
            if (state.server.dryRun) {
                item {
                    NoticeCard(
                        text = "服务端为 dry-run 模式：只写配置，不会下发到 WireGuard。",
                        color = Blue,
                        icon = Icons.Outlined.Info,
                    )
                }
            }
            if (state.server.wgError.isNotBlank()) {
                item {
                    NoticeCard(
                        text = "无法读取 WireGuard 状态：${state.server.wgError}",
                        color = Red,
                        icon = Icons.Outlined.WarningAmber,
                    )
                }
            }
            if (state.server.lastApplyError.isNotBlank()) {
                item {
                    NoticeCard(
                        text = "配置下发失败：${state.server.lastApplyError}",
                        color = Red,
                        icon = Icons.Outlined.WarningAmber,
                    )
                }
            }

            item {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        StatTile(
                            "账户总数", state.stats.total, MaterialTheme.colorScheme.onSurface,
                            Modifier.weight(1f),
                        )
                        StatTile("在线", state.stats.online, Green, Modifier.weight(1f))
                        StatTile("手动冻结", state.stats.frozen, Amber, Modifier.weight(1f))
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        StatTile("流量超限", state.stats.quota, Red, Modifier.weight(1f))
                        StatTile("已过期", state.stats.expired, Red, Modifier.weight(1f))
                        StatTile("7 天内到期", state.stats.expiring, Blue, Modifier.weight(1f))
                    }
                }
            }

            item {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Text(
                        "账户 ${accounts.size} 个",
                        fontSize = 18.sp,
                        fontWeight = FontWeight.Bold,
                        modifier = Modifier.weight(1f),
                    )
                    OutlinedTextField(
                        value = query,
                        onValueChange = { query = it },
                        modifier = Modifier.width(180.dp),
                        placeholder = { Text("搜索名称 / IP", fontSize = 13.sp) },
                        singleLine = true,
                        shape = RoundedCornerShape(12.dp),
                    )
                }
            }

            if (accounts.isEmpty()) {
                item {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(top = 48.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Text(
                            if (query.isBlank()) "还没有账户" else "没有匹配的账户",
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Spacer(Modifier.height(6.dp))
                        Text(
                            if (query.isBlank()) "点右下角「添加账户」创建第一个客户端" else "换个关键词试试",
                            fontSize = 12.sp,
                            color = MaterialTheme.colorScheme.outline,
                        )
                    }
                }
            }

            items(accounts, key = { it.id }) { account ->
                AccountCard(
                    account = account,
                    onClick = { vm.selectAccount(account.id) },
                    onEdit = { editAccount = account },
                    onFreeze = { vm.setFrozen(account.id, !account.manualFrozen) },
                    onDelete = { deleteAccount = account },
                )
            }
        }
    }

    if (showAdd) {
        AccountEditorDialog(
            account = null,
            onDismiss = { showAdd = false },
            onSubmit = { draft ->
                vm.createAccount(draft) { showAdd = false }
            },
        )
    }
    editAccount?.let { account ->
        AccountEditorDialog(
            account = account,
            onDismiss = { editAccount = null },
            onSubmit = { draft ->
                vm.updateAccount(account.id, draft) { editAccount = null }
            },
        )
    }
    deleteAccount?.let { account ->
        DeleteAccountDialog(
            account = account,
            onDismiss = { deleteAccount = null },
            onConfirm = {
                vm.deleteAccount(account.id) { deleteAccount = null }
            },
        )
    }
}

@Composable
private fun NoticeCard(text: String, color: Color, icon: androidx.compose.ui.graphics.vector.ImageVector) {
    Card(
        colors = CardDefaults.cardColors(containerColor = color.copy(alpha = 0.12f)),
        shape = RoundedCornerShape(14.dp),
    ) {
        Row(
            Modifier
                .fillMaxWidth()
                .padding(12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Icon(icon, contentDescription = null, tint = color, modifier = Modifier.size(20.dp))
            Text(text, fontSize = 12.sp, color = color, modifier = Modifier.weight(1f))
        }
    }
}

@Composable
private fun AccountCard(
    account: Account,
    onClick: () -> Unit,
    onEdit: () -> Unit,
    onFreeze: () -> Unit,
    onDelete: () -> Unit,
) {
    var menu by remember { mutableStateOf(false) }
    Card(
        onClick = onClick,
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
        shape = RoundedCornerShape(18.dp),
    ) {
        Column(Modifier.padding(16.dp)) {
            Row(verticalAlignment = Alignment.Top) {
                Column(Modifier.weight(1f)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(
                            account.name,
                            fontSize = 16.sp,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                        Spacer(Modifier.width(8.dp))
                        StatusBadge(account.status)
                    }
                    Spacer(Modifier.height(2.dp))
                    Text(
                        account.ipv4,
                        fontSize = 12.sp,
                        fontFamily = FontFamily.Monospace,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    account.ipv6?.takeIf { it.isNotBlank() }?.let {
                        Text(
                            it,
                            fontSize = 12.sp,
                            fontFamily = FontFamily.Monospace,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
                Box {
                    IconButton(onClick = { menu = true }) {
                        Icon(Icons.Outlined.MoreVert, contentDescription = "账户操作")
                    }
                    DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                        DropdownMenuItem(
                            text = { Text("详情") },
                            leadingIcon = { Icon(Icons.Outlined.Info, contentDescription = null) },
                            onClick = {
                                menu = false
                                onClick()
                            },
                        )
                        DropdownMenuItem(
                            text = { Text("编辑") },
                            leadingIcon = { Icon(Icons.Outlined.Edit, contentDescription = null) },
                            onClick = {
                                menu = false
                                onEdit()
                            },
                        )
                        DropdownMenuItem(
                            text = { Text(if (account.manualFrozen) "解冻" else "冻结") },
                            onClick = {
                                menu = false
                                onFreeze()
                            },
                        )
                        DropdownMenuItem(
                            text = { Text("删除", color = MaterialTheme.colorScheme.error) },
                            leadingIcon = {
                                Icon(
                                    Icons.Outlined.Delete,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.error,
                                )
                            },
                            onClick = {
                                menu = false
                                onDelete()
                            },
                        )
                    }
                }
            }

            Spacer(Modifier.height(12.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(20.dp)) {
                Column(Modifier.weight(1f)) {
                    Text("到期", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(
                        expiryText(account),
                        fontSize = 13.sp,
                        fontWeight = FontWeight.Medium,
                        color = if (account.status == "expired") Red else MaterialTheme.colorScheme.onSurface,
                    )
                }
                Column(Modifier.weight(1f)) {
                    Text("最近握手", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(
                        relativeTime(account.lastHandshake),
                        fontSize = 13.sp,
                        fontWeight = FontWeight.Medium,
                    )
                    if (account.endpoint.isNotBlank()) {
                        Text(
                            account.endpoint,
                            fontSize = 10.sp,
                            fontFamily = FontFamily.Monospace,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }

            Spacer(Modifier.height(10.dp))
            if (account.quotaBytes > 0) {
                val fraction = (account.usedBytes.toFloat() / account.quotaBytes).coerceIn(0f, 1f)
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        "${formatBytes(account.usedBytes)} / ${formatBytes(account.quotaBytes)}",
                        fontSize = 12.sp,
                        modifier = Modifier.weight(1f),
                    )
                    Text(
                        "${(fraction * 100).toInt()}%",
                        fontSize = 12.sp,
                        color = if (fraction >= 1f) Red else MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                Spacer(Modifier.height(6.dp))
                LinearProgressIndicator(
                    progress = { fraction },
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(6.dp)
                        .clip(CircleShape),
                    color = if (fraction >= 1f) Red else MaterialTheme.colorScheme.primary,
                    trackColor = MaterialTheme.colorScheme.surfaceVariant,
                    drawStopIndicator = {},
                )
            } else {
                Text(
                    "本次  ↓ ${formatBytes(account.rx)}   ↑ ${formatBytes(account.tx)}",
                    fontSize = 12.sp,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            Spacer(Modifier.height(6.dp))
            Text(
                ratesText(account),
                fontSize = 11.sp,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}
