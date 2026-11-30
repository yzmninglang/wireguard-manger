package top.ninglang.wgmanager.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.ninglang.wgmanager.Account
import java.time.Duration
import java.time.Instant
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import kotlin.math.abs

fun parseInstant(raw: String?): Instant? {
    if (raw.isNullOrBlank()) return null
    return try {
        Instant.parse(raw)
    } catch (_: Exception) {
        try {
            OffsetDateTime.parse(raw).toInstant()
        } catch (_: Exception) {
            null
        }
    }
}

fun formatBytes(bytes: Long): String {
    if (bytes <= 0) return "0 B"
    val units = arrayOf("B", "KiB", "MiB", "GiB", "TiB", "PiB")
    var value = bytes.toDouble()
    var i = 0
    while (value >= 1024 && i < units.lastIndex) {
        value /= 1024
        i++
    }
    return if (i == 0) "${bytes} B" else String.format("%.1f %s", value, units[i])
}

fun formatRate(kbps: Int): String {
    if (kbps <= 0) return "不限"
    val mbps = kbps / 1024.0
    return if (abs(mbps - mbps.toInt()) < 0.05) "${mbps.toInt()} Mbps"
    else String.format("%.1f Mbps", mbps)
}

fun ratesText(account: Account): String {
    if (account.rateDownKbps <= 0 && account.rateUpKbps <= 0) return "不限速"
    return "↓ ${formatRate(account.rateDownKbps)} / ↑ ${formatRate(account.rateUpKbps)}"
}

fun statusLabel(status: String): String = when (status) {
    "online" -> "在线"
    "frozen" -> "已冻结"
    "expired" -> "已过期"
    "quota" -> "超量"
    else -> "离线"
}

fun statusColor(status: String): Color = when (status) {
    "online" -> Green
    "frozen" -> Amber
    "expired", "quota" -> Red
    else -> Color(0xFF94A3B8)
}

fun expiryText(account: Account): String {
    val exp = parseInstant(account.expiresAt) ?: return "永久"
    val now = Instant.now()
    if (!exp.isAfter(now)) return "已过期"
    val d = Duration.between(now, exp)
    val days = d.toDays()
    val hours = d.toHours() % 24
    return when {
        days > 0 -> "剩余 $days 天 $hours 小时"
        hours > 0 -> "剩余 $hours 小时"
        else -> "剩余 ${d.toMinutes().coerceAtLeast(1)} 分钟"
    }
}

fun relativeTime(raw: String?): String {
    val t = parseInstant(raw) ?: return "从未连接"
    val seconds = Duration.between(t, Instant.now()).seconds
    if (seconds < 0) return "刚刚"
    return when {
        seconds < 60 -> "刚刚"
        seconds < 3600 -> "${seconds / 60} 分钟前"
        seconds < 86_400 -> "${seconds / 3600} 小时前"
        seconds < 2_592_000 -> "${seconds / 86_400} 天前"
        else -> "${seconds / 2_592_000} 个月前"
    }
}

private val dateFmt = DateTimeFormatter.ofPattern("yyyy/MM/dd HH:mm").withZone(ZoneId.systemDefault())

fun formatDate(raw: String?): String {
    val t = parseInstant(raw) ?: return "—"
    return dateFmt.format(t)
}

@Composable
fun StatusBadge(status: String, modifier: Modifier = Modifier) {
    val color = statusColor(status)
    Surface(
        modifier = modifier,
        shape = CircleShape,
        color = color.copy(alpha = 0.15f),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Spacer(
                Modifier
                    .width(7.dp)
                    .height(7.dp)
                    .background(color, CircleShape)
            )
            Text(
                statusLabel(status),
                color = color,
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
            )
        }
    }
}

@Composable
fun StatTile(label: String, value: Int, color: Color, modifier: Modifier = Modifier) {
    Card(
        modifier = modifier,
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceVariant),
        shape = RoundedCornerShape(16.dp),
    ) {
        Column(Modifier.padding(horizontal = 14.dp, vertical = 12.dp)) {
            Text(label, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.height(4.dp))
            Text(
                value.toString(),
                fontSize = 24.sp,
                fontWeight = FontWeight.Bold,
                color = color,
            )
        }
    }
}

@Composable
fun InfoRow(label: String, value: String, mono: Boolean = false) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(vertical = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(
            label,
            modifier = Modifier.width(92.dp),
            fontSize = 13.sp,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Text(
            value.ifBlank { "—" },
            modifier = Modifier.weight(1f),
            fontSize = 13.sp,
            fontFamily = if (mono) FontFamily.Monospace else FontFamily.Default,
            textAlign = TextAlign.End,
        )
    }
}

@Composable
fun SectionCard(
    title: String,
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    Card(
        modifier = modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
        shape = RoundedCornerShape(18.dp),
    ) {
        Column(Modifier.padding(16.dp)) {
            Text(
                title,
                fontSize = 14.sp,
                fontWeight = FontWeight.SemiBold,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Spacer(Modifier.height(10.dp))
            content()
        }
    }
}
