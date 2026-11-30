package top.ninglang.wgmanager.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

val Teal = Color(0xFF2DD4BF)
val TealDark = Color(0xFF0F766E)
val Ink = Color(0xFF0B1220)
val SurfaceDark = Color(0xFF111A2B)
val SurfaceDark2 = Color(0xFF162135)
val Green = Color(0xFF34D399)
val Amber = Color(0xFFFBBF24)
val Red = Color(0xFFF87171)
val Blue = Color(0xFF60A5FA)

private val DarkColors = darkColorScheme(
    primary = Teal,
    onPrimary = Color(0xFF00201C),
    primaryContainer = Color(0xFF0F3D38),
    onPrimaryContainer = Color(0xFFB8FFF5),
    secondary = Color(0xFF93C5FD),
    onSecondary = Color(0xFF08213F),
    tertiary = Amber,
    background = Ink,
    onBackground = Color(0xFFE6EDF7),
    surface = SurfaceDark,
    onSurface = Color(0xFFE6EDF7),
    surfaceVariant = SurfaceDark2,
    onSurfaceVariant = Color(0xFF9FB0C7),
    outline = Color(0xFF334155),
    error = Red,
    onError = Color(0xFF2B0808),
    errorContainer = Color(0xFF4A1515),
    onErrorContainer = Color(0xFFFFDAD6),
)

private val LightColors = lightColorScheme(
    primary = TealDark,
    onPrimary = Color.White,
    primaryContainer = Color(0xFFCCFBF1),
    onPrimaryContainer = Color(0xFF042F2E),
    secondary = Color(0xFF0369A1),
    tertiary = Color(0xFFB45309),
    background = Color(0xFFF6F8FB),
    surface = Color.White,
    surfaceVariant = Color(0xFFEEF2F7),
    onSurfaceVariant = Color(0xFF475569),
    outline = Color(0xFFCBD5E1),
    error = Color(0xFFB91C1C),
)

@Composable
fun WgManagerTheme(content: @Composable () -> Unit) {
    val dark = isSystemInDarkTheme()
    MaterialTheme(
        colorScheme = if (dark) DarkColors else LightColors,
        typography = Typography(),
        content = content,
    )
}
