package top.ninglang.wgmanager.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.Logout
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Switch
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.ninglang.wgmanager.AppViewModel
import top.ninglang.wgmanager.Settings

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(vm: AppViewModel) {
    val state = vm.ui.state ?: return
    val s = state.settings

    var endpoint by remember { mutableStateOf(s.endpoint) }
    var dns by remember { mutableStateOf(s.dns.orEmpty().joinToString(", ")) }
    var allowed by remember { mutableStateOf(s.clientAllowedIPs.orEmpty().joinToString(", ")) }
    var keepalive by remember { mutableStateOf(s.persistentKeepalive.toString()) }
    var mtu by remember { mutableStateOf(s.mtu.toString()) }
    var v4 by remember { mutableStateOf(s.v4cidr) }
    var v6 by remember { mutableStateOf(s.v6prefix) }
    var usePsk by remember { mutableStateOf(s.usePsk) }
    var clientIPv6 by remember { mutableStateOf(s.clientIPv6) }

    var currentPwd by remember { mutableStateOf("") }
    var newPwd by remember { mutableStateOf("") }
    var confirmPwd by remember { mutableStateOf("") }

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            TopAppBar(
                title = { Text("设置") },
                navigationIcon = {
                    IconButton(onClick = vm::closeSettings) {
                        Icon(Icons.AutoMirrored.Outlined.ArrowBack, contentDescription = "返回")
                    }
                },
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = MaterialTheme.colorScheme.background,
                ),
            )
        },
    ) { padding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .verticalScroll(rememberScrollState())
                .imePadding()
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            SectionCard("客户端配置") {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    OutlinedTextField(
                        value = endpoint,
                        onValueChange = { endpoint = it },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("服务器 Endpoint") },
                        placeholder = { Text("vpn.example.com:51820") },
                        supportingText = { Text("客户端连接地址：域名或公网 IP + WireGuard 端口") },
                        singleLine = true,
                    )
                    OutlinedTextField(
                        value = dns,
                        onValueChange = { dns = it },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("DNS") },
                        placeholder = { Text("119.29.29.29, 223.5.5.5") },
                        singleLine = true,
                    )
                    OutlinedTextField(
                        value = allowed,
                        onValueChange = { allowed = it },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("客户端 AllowedIPs") },
                        placeholder = { Text("0.0.0.0/0, ::/0") },
                        singleLine = true,
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        OutlinedTextField(
                            value = keepalive,
                            onValueChange = { keepalive = it.filter { c -> c.isDigit() } },
                            modifier = Modifier.weight(1f),
                            label = { Text("Keepalive 秒") },
                            singleLine = true,
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                        )
                        OutlinedTextField(
                            value = mtu,
                            onValueChange = { mtu = it.filter { c -> c.isDigit() } },
                            modifier = Modifier.weight(1f),
                            label = { Text("MTU") },
                            supportingText = { Text("0 = 默认") },
                            singleLine = true,
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                        )
                    }
                    OutlinedTextField(
                        value = v4,
                        onValueChange = { v4 = it },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("IPv4 地址池") },
                        placeholder = { Text("192.168.54.0/24") },
                        singleLine = true,
                    )
                    OutlinedTextField(
                        value = v6,
                        onValueChange = { v6 = it },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("IPv6 前缀") },
                        placeholder = { Text("fd23:23:25::/64") },
                        singleLine = true,
                    )
                    SwitchRow(
                        title = "新账户默认生成 PSK",
                        subtitle = "预共享密钥，增加一层对称加密",
                        checked = usePsk,
                        onChange = { usePsk = it },
                    )
                    SwitchRow(
                        title = "客户端启用 IPv6",
                        subtitle = "服务器没有 IPv6 出口时建议关闭",
                        checked = clientIPv6,
                        onChange = { clientIPv6 = it },
                    )
                    Button(
                        onClick = {
                            val p = keepalive.toIntOrNull()
                            val m = mtu.toIntOrNull()
                            if (p == null || m == null) {
                                return@Button
                            }
                            vm.saveSettings(
                                Settings(
                                    endpoint = endpoint.trim(),
                                    dns = splitList(dns),
                                    clientAllowedIPs = splitList(allowed),
                                    persistentKeepalive = p,
                                    mtu = m,
                                    v4cidr = v4.trim(),
                                    v6prefix = v6.trim(),
                                    usePsk = usePsk,
                                    clientIPv6 = clientIPv6,
                                )
                            ) {}
                        },
                        enabled = !vm.ui.loading,
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        if (vm.ui.loading) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(18.dp),
                                strokeWidth = 2.dp,
                                color = MaterialTheme.colorScheme.onPrimary,
                            )
                            Spacer(Modifier.width(8.dp))
                            Text("保存中…")
                        } else {
                            Text("保存设置")
                        }
                    }
                }
            }

            SectionCard("修改管理密码") {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    OutlinedTextField(
                        value = currentPwd,
                        onValueChange = { currentPwd = it },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("当前密码") },
                        singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                    )
                    OutlinedTextField(
                        value = newPwd,
                        onValueChange = { newPwd = it },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("新密码（至少 8 位）") },
                        singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                    )
                    OutlinedTextField(
                        value = confirmPwd,
                        onValueChange = { confirmPwd = it },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("确认新密码") },
                        singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                    )
                    OutlinedButton(
                        onClick = {
                            vm.changePassword(currentPwd, newPwd, confirmPwd) {
                                currentPwd = ""
                                newPwd = ""
                                confirmPwd = ""
                            }
                        },
                        enabled = currentPwd.isNotBlank() && newPwd.isNotBlank(),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text("修改密码")
                    }
                }
            }

            SectionCard("服务器") {
                InfoRow("版本", "v${state.server.version}")
                InfoRow("接口", state.server.iface)
                InfoRow("监听端口", state.server.listenPort.toString())
                InfoRow("地址", state.server.addresses?.joinToString(", ").orEmpty())
                InfoRow("限速模式", state.server.rateMode)
                InfoRow("公钥", state.server.publicKey, mono = true)
                InfoRow("配置文件", state.server.confPath, mono = true)
            }

            OutlinedButton(
                onClick = vm::logout,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Icon(Icons.Outlined.Logout, contentDescription = null)
                Spacer(Modifier.width(8.dp))
                Text("退出登录")
            }
            Spacer(Modifier.height(24.dp))
        }
    }
}

@Composable
private fun SwitchRow(
    title: String,
    subtitle: String,
    checked: Boolean,
    onChange: (Boolean) -> Unit,
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(title, fontSize = 14.sp, fontWeight = FontWeight.Medium)
            Text(
                subtitle,
                fontSize = 11.sp,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Switch(checked = checked, onCheckedChange = onChange)
    }
}

private fun splitList(raw: String): List<String> =
    raw.split(',', '，', '\n', ' ').map { it.trim() }.filter { it.isNotEmpty() }
