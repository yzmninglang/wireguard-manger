package top.ninglang.wgmanager.ui

import android.graphics.BitmapFactory
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.ui.window.Dialog
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.DialogProperties
import top.ninglang.wgmanager.Account
import top.ninglang.wgmanager.AccountDraft
import top.ninglang.wgmanager.ConfigEnvelope
import top.ninglang.wgmanager.AppViewModel
import kotlin.math.roundToLong

@Composable
fun AccountEditorDialog(
    account: Account?,
    onDismiss: () -> Unit,
    onSubmit: (AccountDraft) -> Unit,
) {
    val isEdit = account != null
    var name by remember { mutableStateOf(account?.name ?: "") }
    var email by remember { mutableStateOf(account?.email ?: "") }
    var note by remember { mutableStateOf(account?.note ?: "") }
    var quota by remember { mutableStateOf(gibText(account?.quotaBytes ?: 0)) }
    var down by remember { mutableStateOf(mbpsText(account?.rateDownKbps ?: 0)) }
    var up by remember { mutableStateOf(mbpsText(account?.rateUpKbps ?: 0)) }
    var extras by remember { mutableStateOf(account?.extraAllowedIPs?.joinToString(", ") ?: "") }
    var psk by remember { mutableStateOf(true) }
    var days by remember { mutableStateOf("0") }
    var localError by remember { mutableStateOf<String?>(null) }

    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .padding(20.dp),
            shape = RoundedCornerShape(24.dp),
            color = MaterialTheme.colorScheme.surface,
            tonalElevation = 6.dp,
        ) {
            Column(
                modifier = Modifier
                    .heightIn(max = 640.dp)
                    .verticalScroll(rememberScrollState())
                    .padding(20.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text(
                    if (isEdit) "编辑账户" else "添加账户",
                    fontSize = 20.sp,
                    fontWeight = FontWeight.Bold,
                )
                if (!isEdit) {
                    Text(
                        "创建后自动分配未使用的 IPv4 / IPv6，并生成客户端密钥。",
                        fontSize = 12.sp,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }

                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text("名称 *") },
                    placeholder = { Text("例如：张三的 iPhone") },
                    singleLine = true,
                )
                OutlinedTextField(
                    value = email,
                    onValueChange = { email = it },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text("邮箱（可选）") },
                    singleLine = true,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email),
                )
                OutlinedTextField(
                    value = note,
                    onValueChange = { note = it },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text("备注（可选）") },
                    singleLine = true,
                )

                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    OutlinedTextField(
                        value = down,
                        onValueChange = { down = it },
                        modifier = Modifier.weight(1f),
                        label = { Text("下行 Mbps") },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                    )
                    OutlinedTextField(
                        value = up,
                        onValueChange = { up = it },
                        modifier = Modifier.weight(1f),
                        label = { Text("上行 Mbps") },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                    )
                }

                OutlinedTextField(
                    value = quota,
                    onValueChange = { quota = it },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text("流量额度 GiB") },
                    supportingText = { Text("0 = 不限；用满后自动冻结") },
                    singleLine = true,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                )

                OutlinedTextField(
                    value = extras,
                    onValueChange = { extras = it },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text("额外 AllowedIPs（可选）") },
                    placeholder = { Text("192.168.64.0/24，多个用逗号分隔") },
                    singleLine = true,
                )

                if (!isEdit) {
                    OutlinedTextField(
                        value = days,
                        onValueChange = { days = it },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("有效期（天）") },
                        supportingText = { Text("0 = 永久；到期自动冻结") },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    )
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text("生成预共享密钥（PSK）", fontSize = 14.sp)
                            Text(
                                "推荐开启，客户端配置会自动包含",
                                fontSize = 11.sp,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        Switch(checked = psk, onCheckedChange = { psk = it })
                    }
                }

                localError?.let {
                    Text(it, color = MaterialTheme.colorScheme.error, fontSize = 12.sp)
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.End,
                ) {
                    TextButton(onClick = onDismiss) { Text("取消") }
                    Spacer(Modifier.width(8.dp))
                    Button(
                        onClick = {
                            if (name.isBlank()) {
                                localError = "名称不能为空"
                                return@Button
                            }
                            if (down.toDoubleOrNull() == null || up.toDoubleOrNull() == null ||
                                quota.toDoubleOrNull() == null || days.toLongOrNull() == null
                            ) {
                                localError = "限速、配额和有效期需要填写数字"
                                return@Button
                            }
                            localError = null
                            onSubmit(
                                AccountDraft(
                                    name = name.trim(),
                                    email = email.trim(),
                                    note = note.trim(),
                                    quotaGiB = quota.trim().ifBlank { "0" },
                                    downMbps = down.trim().ifBlank { "0" },
                                    upMbps = up.trim().ifBlank { "0" },
                                    extraAllowedIPs = extras,
                                    psk = psk,
                                    expiryDays = days.trim().ifBlank { "0" },
                                )
                            )
                        },
                    ) { Text(if (isEdit) "保存" else "创建") }
                }
            }
        }
    }
}

@Composable
fun DeleteAccountDialog(account: Account, onDismiss: () -> Unit, onConfirm: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("删除账户？") },
        text = {
            Text("「${account.name}」的密钥、配额记录和连接事件都会被删除，且不可恢复。")
        },
        confirmButton = {
            Button(onClick = onConfirm) { Text("删除") }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("取消") }
        },
    )
}

@Composable
fun ExpiryDialog(
    account: Account,
    onDismiss: () -> Unit,
    onConfirm: (mode: String, amount: Long, unit: String) -> Unit,
) {
    var mode by remember { mutableStateOf("now") }
    var amount by remember { mutableStateOf("30") }
    var unit by remember { mutableStateOf("days") }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("设置有效期") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    "当前：${expiryText(account)}",
                    fontSize = 12.sp,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                listOf(
                    "never" to "永久",
                    "now" to "从现在起",
                    "extend" to "在现到期时间上追加",
                ).forEach { (value, label) ->
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        RadioButton(selected = mode == value, onClick = { mode = value })
                        Text(label, fontSize = 14.sp)
                    }
                }
                if (mode != "never") {
                    OutlinedTextField(
                        value = amount,
                        onValueChange = { amount = it.filter { c -> c.isDigit() } },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("时长") },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        FilterChip(
                            selected = unit == "hours",
                            onClick = { unit = "hours" },
                            label = { Text("小时") },
                        )
                        FilterChip(
                            selected = unit == "days",
                            onClick = { unit = "days" },
                            label = { Text("天") },
                        )
                    }
                }
            }
        },
        confirmButton = {
            Button(
                onClick = {
                    val n = amount.toLongOrNull() ?: 0
                    if (mode != "never" && n <= 0) return@Button
                    onConfirm(mode, n, unit)
                },
            ) { Text("确定") }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("取消") }
        },
    )
}

@Composable
fun ConfigDialog(vm: AppViewModel, account: Account, onDismiss: () -> Unit) {
    var loading by remember { mutableStateOf(true) }
    var error by remember { mutableStateOf<String?>(null) }
    var config by remember { mutableStateOf<ConfigEnvelope?>(null) }
    val clipboard = LocalClipboardManager.current

    LaunchedEffect(account.id) {
        loading = true
        vm.fetchConfig(account.id) { result ->
            loading = false
            result.onSuccess { config = it }
                .onFailure { error = it.message ?: "读取配置失败" }
        }
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("客户端配置") },
        text = {
            Column {
                when {
                    loading -> Box(
                        Modifier
                            .fillMaxWidth()
                            .height(160.dp),
                        contentAlignment = Alignment.Center,
                    ) { CircularProgressIndicator() }

                    error != null -> Text(
                        error ?: "",
                        color = MaterialTheme.colorScheme.error,
                        fontSize = 13.sp,
                    )

                    else -> {
                        Text(
                            "WireGuard App → 添加隧道 → 从文件或二维码导入",
                            fontSize = 12.sp,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Spacer(Modifier.height(10.dp))
                        Surface(
                            color = MaterialTheme.colorScheme.surfaceVariant,
                            shape = RoundedCornerShape(12.dp),
                        ) {
                            Text(
                                config?.config.orEmpty(),
                                modifier = Modifier
                                    .heightIn(max = 320.dp)
                                    .verticalScroll(rememberScrollState())
                                    .padding(12.dp),
                                fontFamily = FontFamily.Monospace,
                                fontSize = 11.sp,
                            )
                        }
                    }
                }
            }
        },
        confirmButton = {
            if (config != null) {
                Button(onClick = {
                    clipboard.setText(AnnotatedString(config?.config.orEmpty()))
                }) {
                    Icon(Icons.Outlined.ContentCopy, contentDescription = null, modifier = Modifier.size(16.dp))
                    Spacer(Modifier.width(6.dp))
                    Text("复制")
                }
            } else {
                TextButton(onClick = onDismiss) { Text("关闭") }
            }
        },
        dismissButton = {
            if (config != null) TextButton(onClick = onDismiss) { Text("关闭") }
        },
    )
}

@Composable
fun QrDialog(vm: AppViewModel, account: Account, onDismiss: () -> Unit) {
    var loading by remember { mutableStateOf(true) }
    var error by remember { mutableStateOf<String?>(null) }
    var bitmap by remember { mutableStateOf<androidx.compose.ui.graphics.ImageBitmap?>(null) }

    LaunchedEffect(account.id) {
        vm.fetchQr(account.id) { result ->
            loading = false
            result.onSuccess {
                val bmp = BitmapFactory.decodeByteArray(it, 0, it.size)
                if (bmp == null) error = "二维码图片解码失败" else bitmap = bmp.asImageBitmap()
            }.onFailure { error = it.message ?: "二维码生成失败" }
        }
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("扫码导入") },
        text = {
            Column(
                modifier = Modifier.fillMaxWidth(),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                when {
                    loading -> Box(
                        Modifier
                            .fillMaxWidth()
                            .height(220.dp),
                        contentAlignment = Alignment.Center,
                    ) { CircularProgressIndicator() }

                    error != null -> Text(
                        error ?: "",
                        color = MaterialTheme.colorScheme.error,
                        fontSize = 13.sp,
                        textAlign = TextAlign.Center,
                    )

                    bitmap != null -> {
                        Surface(color = androidx.compose.ui.graphics.Color.White, shape = RoundedCornerShape(12.dp)) {
                            Image(
                                bitmap = bitmap!!,
                                contentDescription = "WireGuard 配置二维码",
                                modifier = Modifier
                                    .padding(12.dp)
                                    .size(260.dp),
                            )
                        }
                        Spacer(Modifier.height(10.dp))
                        Text(
                            "用手机上的 WireGuard App 扫描此二维码",
                            fontSize = 12.sp,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }
        },
        confirmButton = {
            TextButton(onClick = onDismiss) { Text("关闭") }
        },
    )
}

private fun gibText(bytes: Long): String {
    if (bytes <= 0) return "0"
    val gib = bytes / (1024.0 * 1024.0 * 1024.0)
    return if (gib == gib.roundToLong().toDouble()) gib.roundToLong().toString()
    else String.format("%.2f", gib)
}

private fun mbpsText(kbps: Int): String {
    if (kbps <= 0) return "0"
    val mbps = kbps / 1024.0
    return if (mbps == mbps.roundToLong().toDouble()) mbps.roundToLong().toString()
    else String.format("%.1f", mbps)
}
