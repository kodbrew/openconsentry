package com.kodbrew.openconsentry.android

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.kodbrew.openconsentry.ConsentTheme
import com.kodbrew.openconsentry.ThemeColors
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.double
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File
import java.util.Locale

/** sdk/theme-vectors.json, shared by every SDK and the panel: found by walking up from the module. */
private fun vectorsFile(): File {
    var dir: File? = File("").absoluteFile
    while (dir != null) {
        File(dir, "sdk/theme-vectors.json").takeIf { it.isFile }?.let { return it }
        File(dir, "theme-vectors.json").takeIf { it.isFile && dir.name == "sdk" }?.let { return it }
        dir = dir.parentFile
    }
    throw AssertionError("sdk/theme-vectors.json not found above ${File("").absolutePath}")
}

private val tokenNames = listOf("accent", "accent_foreground", "background", "surface", "text", "secondary_text", "border", "error")
private val derivedNames = listOf(
    "accent_pressed", "accent_text", "accent_line", "disabled_fill", "disabled_text", "disabled_outline",
    "subtle_fill", "divider", "error_surface",
)

/** A vector's input, read with the wire's snake_case names only. */
private fun input(o: JsonObject): TokenInput {
    fun c(k: String) = o[k]?.jsonPrimitive?.content?.let { Rgb.parse(it) ?: throw AssertionError("bad colour $k") }
    return TokenInput(c("accent"), c("accent_foreground"), c("background"), c("surface"), c("text"), c("secondary_text"), c("border"), c("error"))
}

class ThemeTest {
    private val vectors = Json.parseToJsonElement(vectorsFile().readText()).jsonArray.map { it.jsonObject }

    @Test
    fun everyVectorDerivesExactlyTheSameColours() {
        assertTrue(vectors.size >= 12)
        assertTrue("some vectors have two levels", vectors.any { "server" in it })
        for ((i, v) in vectors.withIndex()) {
            val dark = v["mode"]!!.jsonPrimitive.content == "dark"
            // "input" is the code level alone; "code" and "server" are the two levels.
            val layers = if ("input" in v) {
                listOf(input(v["input"]!!.jsonObject))
            } else {
                listOf(input(v["code"]!!.jsonObject), input(v["server"]!!.jsonObject))
            }
            val r = resolveColors(dark, layers)
            val tokens = v["tokens"]!!.jsonObject
            for (name in tokenNames) {
                assertEquals("vector $i token $name", tokens[name]!!.jsonPrimitive.content, Rgb.hex(r.tokens[name]))
            }
            val derived = v["derived"]!!.jsonObject
            for (name in derivedNames) {
                assertEquals("vector $i derived $name", derived[name]!!.jsonPrimitive.content, Rgb.hex(r.derived[name]))
            }
            val scrim = derived["scrim"]!!.jsonObject
            assertEquals("vector $i scrim", scrim["color"]!!.jsonPrimitive.content, Rgb.hex(r.derived.scrimColor))
            assertEquals("vector $i scrim alpha", scrim["alpha"]!!.jsonPrimitive.double, r.derived.scrimAlpha, 0.0)
            assertEquals("vector $i edge", derived["accent_needs_edge"]!!.jsonPrimitive.boolean, r.derived.accentNeedsEdge)
            val failed = r.failed.map {
                "${it.foreground} on ${it.background} ${"%.2f".format(Locale.ROOT, it.ratio)}:1 < ${it.minimum.toString().removeSuffix(".0")}:1"
            }
            assertEquals("vector $i failed checks", v["failed_checks"]!!.jsonArray.map { it.jsonPrimitive.content }, failed)
        }
    }

    @Test
    fun theWarningUsesTheWireNames() {
        val r = resolveColors(false, listOf(TokenInput(accent = 0xF59E0B, accentForeground = 0xFFFFFF)))
        assertEquals(listOf("accent_foreground on accent is 2.15:1, needs 4.5:1"), r.failed.map { it.message })
        assertEquals("border on surface is 2.50:1, needs 3:1", Check("border", "surface", 2.5, 3.0).message)
    }

    @Test
    fun contrastMaths() {
        assertEquals(21.0, Rgb.contrast(Rgb.WHITE, Rgb.BLACK), 1e-9)
        assertEquals(1.0, Rgb.contrast(0x777777, 0x777777), 1e-9)
        // DESIGN.md's measured contrasts of the defaults.
        assertEquals(5.22, Rgb.contrast(0x0E7A6D, 0xFFFFFF), 0.005)
        assertEquals(7.72, Rgb.contrast(0x3FB9A7, 0x0E1222), 0.005)
        assertEquals(16.07, Rgb.contrast(0x18203A, 0xFFFFFF), 0.005)
        assertEquals(5.70, Rgb.contrast(0x596178, 0xF5F6F8), 0.005)
        assertEquals(3.50, Rgb.contrast(0x66708C, 0x151A2E), 0.005)
        assertEquals(0x0E7A6D, Rgb.mix(0x0E7A6D, 0xFFFFFF, 0.0))
        assertEquals(0xFFFFFF, Rgb.mix(0x0E7A6D, 0xFFFFFF, 1.0))
        assertEquals(0x808080, Rgb.mix(0x000000, 0xFFFFFF, 0.5)) // 127.5 rounds half up
        assertEquals(0xFFFFFF, Rgb.autoForeground(0x2563EB))
        assertEquals(Rgb.NIGHT, Rgb.autoForeground(0xF59E0B))
        assertEquals(Rgb.BLACK, Rgb.autoForeground(0x777777))
        assertEquals(null, Rgb.parse("#FFF"))
        assertEquals(null, Rgb.parse("2563EB"))
        assertEquals(0x2563EB, Rgb.parse("#2563eb"))
    }

    @Test
    fun theDefaultThemesPassEveryCheck() {
        for (dark in listOf(false, true)) {
            val r = resolveColors(dark, emptyList())
            assertEquals(11, r.checks.size)
            assertEquals(emptyList<Check>(), r.failed)
        }
        assertEquals(emptyList<ContrastIssue>(), OpenConsentryTheme().validate())
        assertEquals(Color(0xFF0E7A6D), OpenConsentryColors.DefaultLight.accent)
        assertEquals(Color(0xFF3FB9A7), OpenConsentryColors.DefaultDark.accent)
    }

    @Test
    fun codeWinsOverTheServerWhichWinsOverTheDefaultsPerToken() {
        val code = OpenConsentryTheme(light = OpenConsentryColors(accent = Color(0xFF2563EB)))
        val server = ConsentTheme(
            light = ThemeColors(accent = "#F59E0B", surface = "#FAFAFA"),
            dark = ThemeColors(accent = "#F59E0B"),
        )
        val light = resolveColors(false, code.layers(false, server)).tokens
        assertEquals("code", 0x2563EB, light.accent)
        assertEquals("server", 0xFAFAFA, light.surface)
        assertEquals("default", LightDefaults.text, light.text)
        assertEquals("picked for the code's accent", Rgb.WHITE, light.accentForeground)

        val dark = resolveColors(true, code.layers(true, server)).tokens
        assertEquals("code sets light only: the server's dark accent", 0xF59E0B, dark.accent)
        assertEquals(Rgb.NIGHT, dark.accentForeground)
        assertEquals(DarkDefaults.surface, dark.surface)
    }

    @Test
    fun accentAndForegroundResolveAsAPair() {
        val amber = Color(0xFFF59E0B)
        fun fg(code: OpenConsentryColors, server: ThemeColors) =
            resolveColors(false, OpenConsentryTheme(light = code).layers(false, ConsentTheme(light = server))).tokens
                .let { it.accent to it.accentForeground }

        assertEquals(
            "code accent only: the server's foreground is ignored",
            0xF59E0B to Rgb.NIGHT,
            fg(OpenConsentryColors(accent = amber), ThemeColors(accent = "#2563EB", accentForeground = "#FFFFFF")),
        )
        assertEquals(
            "code sets both",
            0xF59E0B to Rgb.WHITE,
            fg(OpenConsentryColors(accent = amber, accentForeground = Color.White), ThemeColors(accentForeground = "#0E1222")),
        )
        assertEquals("the server's pair", 0xF59E0B to Rgb.WHITE, fg(OpenConsentryColors(), ThemeColors(accent = "#F59E0B", accentForeground = "#FFFFFF")))
        assertEquals("the server's accent alone", 0xF59E0B to Rgb.NIGHT, fg(OpenConsentryColors(), ThemeColors(accent = "#F59E0B")))
        assertEquals(
            "code foreground alone goes with the accent in effect",
            0x2563EB to 0x0E1222,
            fg(OpenConsentryColors(accentForeground = Color(0xFF0E1222)), ThemeColors(accent = "#2563EB")),
        )
        assertEquals(
            "a server foreground with the default accent",
            LightDefaults.accent to 0x0E1222,
            fg(OpenConsentryColors(), ThemeColors(accentForeground = "#0E1222")),
        )
        assertEquals("nothing set", LightDefaults.accent to LightDefaults.accentForeground, fg(OpenConsentryColors(), ThemeColors()))
    }

    @Test
    fun validateReportsTheForegroundInEffect() {
        val server = ConsentTheme(light = ThemeColors(accent = "#F59E0B", accentForeground = "#FFFFFF"))
        assertEquals(
            listOf(ContrastIssue("light", "accent_foreground", "accent", Rgb.contrast(0xFFFFFF, 0xF59E0B), 4.5)),
            OpenConsentryTheme().validate(server),
        )
        val code = OpenConsentryTheme(light = OpenConsentryColors(accent = Color(0xFFF59E0B)))
        assertEquals(emptyList<ContrastIssue>(), code.validate(server))
    }

    @Test
    fun theDeprecatedAccentColorSetsBothModesUnlessTheThemeDoes() {
        val blue = Color(0xFF2563EB)
        val t = OpenConsentryTheme().withAccent(blue)
        assertEquals(blue, t.light.accent)
        assertEquals(blue, t.dark.accent)
        val keep = OpenConsentryTheme(dark = OpenConsentryColors(accent = Color.Red)).withAccent(blue)
        assertEquals(blue, keep.light.accent)
        assertEquals(Color.Red, keep.dark.accent)
        assertEquals(OpenConsentryTheme(), OpenConsentryTheme().withAccent(Color.Unspecified))
    }

    @Test
    fun fontFamilyWinsOverEveryName() {
        val server = ConsentTheme(fontFamily = "Inter")
        assertEquals(null, fontName(OpenConsentryTheme(fontFamily = FontFamily.Serif, fontFamilyName = "Lato"), server))
        assertEquals("Lato", fontName(OpenConsentryTheme(fontFamilyName = " Lato "), server))
        assertEquals("Inter", fontName(OpenConsentryTheme(fontFamilyName = " "), server))
        assertEquals(null, fontName(OpenConsentryTheme(), null))
    }

    @Test
    fun radius() {
        assertEquals(8f, mergedRadius(Dp.Unspecified, null))
        assertEquals(12f, mergedRadius(Dp.Unspecified, 12.0))
        assertEquals(4f, mergedRadius(4.dp, 12.0))
        assertEquals(24f, mergedRadius(40.dp, null))
        assertEquals(0f, mergedRadius((-1).dp, null))
    }

    @Test
    fun fontNamesBecomeResourceNames() {
        assertEquals("inter", fontResourceName("Inter"))
        assertEquals("ibm_plex_sans", fontResourceName(" IBM Plex Sans "))
        assertEquals("source_sans_3", fontResourceName("Source-Sans 3"))
        assertEquals("", fontResourceName("--"))
    }
}
