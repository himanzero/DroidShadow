package com.droidshadow.companion.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp

val PrismCobalt = Color(0xFF2B44C4)
val PrismViolet = Color(0xFF7C3AED)
val PrismCoral = Color(0xFFFF7847)
val PrismEmerald = Color(0xFF0F9D6E)
val PrismAmber = Color(0xFFD97706)

private val PrismPearlLight = lightColorScheme(
    primary = PrismViolet,
    onPrimary = Color.White,
    secondary = PrismCobalt,
    onSecondary = Color.White,
    tertiary = PrismCoral,
    background = Color(0xFFF6F4FB),
    onBackground = Color(0xFF161830),
    surface = Color(0xFFFFFFFF),
    onSurface = Color(0xFF161830),
    surfaceVariant = Color(0xFFEEEAF9),
    onSurfaceVariant = Color(0xFF4C4F72),
    outline = Color(0x332B44C4),
)

private val PrismTwilightDark = darkColorScheme(
    primary = Color(0xFF9D7BFF),
    onPrimary = Color(0xFF0F1124),
    secondary = Color(0xFF6B85FF),
    onSecondary = Color(0xFF0F1124),
    tertiary = Color(0xFFFF8A4C),
    background = Color(0xFF0F1124),
    onBackground = Color(0xFFF7F6FC),
    surface = Color(0xFF191C38),
    onSurface = Color(0xFFF7F6FC),
    surfaceVariant = Color(0xFF23274D),
    onSurfaceVariant = Color(0xFFC2BFE0),
    outline = Color(0x38D6CEFF),
)

private val DroidShadowTypography = Typography(
    headlineSmall = TextStyle(
        fontSize = 22.sp,
        lineHeight = 29.sp,
        fontWeight = FontWeight.Bold,
        letterSpacing = (-0.2).sp,
    ),
    titleMedium = TextStyle(
        fontSize = 16.sp,
        lineHeight = 23.sp,
        fontWeight = FontWeight.SemiBold,
    ),
    titleSmall = TextStyle(
        fontSize = 14.5.sp,
        lineHeight = 20.sp,
        fontWeight = FontWeight.SemiBold,
    ),
    bodyMedium = TextStyle(
        fontSize = 14.sp,
        lineHeight = 21.sp,
    ),
    bodySmall = TextStyle(
        fontSize = 12.5.sp,
        lineHeight = 18.5.sp,
    ),
    labelLarge = TextStyle(
        fontSize = 13.5.sp,
        lineHeight = 18.sp,
        fontWeight = FontWeight.Medium,
    ),
    labelMedium = TextStyle(
        fontSize = 12.sp,
        lineHeight = 16.sp,
        fontWeight = FontWeight.Medium,
    ),
)

@Composable
fun DroidShadowTheme(
    darkTheme: Boolean = isSystemInDarkTheme(),
    content: @Composable () -> Unit,
) {
    MaterialTheme(
        colorScheme = if (darkTheme) PrismTwilightDark else PrismPearlLight,
        typography = DroidShadowTypography,
        content = content,
    )
}
