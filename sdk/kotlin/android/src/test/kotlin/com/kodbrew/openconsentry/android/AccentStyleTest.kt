package com.kodbrew.openconsentry.android

import androidx.compose.ui.graphics.Color
import com.kodbrew.openconsentry.ConsentClient
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class AccentStyleTest {
    private val darkSurfaces = listOf(0xFF000000, 0xFF111111, 0xFF141218, 0xFF1C1C1E, 0xFF2C2C2E).map { Color(it) }

    @Test
    fun lightKeepsTheDefaultAccent() {
        val s = accentStyle(Color.Unspecified, dark = false)
        assertEquals(Color(0xFF1F4FD1), s.fill)
        assertEquals(Color(0xFFFFFFFF), s.text)
        assertTrue(contrastRatio(s.fill, s.text) >= 4.5)
        assertTrue(contrastRatio(s.fill, Color.White) >= 4.5)
    }

    @Test
    fun darkUsesALighterTintOfTheSameHue() {
        val s = accentStyle(Color.Unspecified, dark = true)
        assertEquals(Color(0xFF7D9FFF), s.fill)
        assertEquals(Color(0xFF111111), s.text)
        assertTrue(relativeLuminance(s.fill) > relativeLuminance(AccentLight))
        for (surface in darkSurfaces) assertTrue(contrastRatio(s.fill, surface) >= 4.5)
        assertTrue(contrastRatio(s.fill, s.text) >= 4.5)
    }

    @Test
    fun customAccentStaysAsGivenInBothModes() {
        val custom = Color(0xFF008060)
        for (dark in listOf(false, true)) {
            val s = accentStyle(custom, dark)
            assertEquals(custom, s.fill)
            assertTrue(contrastRatio(s.fill, s.text) >= 4.5)
        }
        assertEquals(Color(0xFF111111), accentStyle(Color(0xFFFFD400), dark = true).text)
    }

    @Test
    fun contrastMaths() {
        assertEquals(21.0, contrastRatio(Color.Black, Color.White), 0.001)
        assertEquals(6.78, contrastRatio(Color(0xFF1F4FD1), Color.White), 0.01)
        assertEquals(5.49, contrastRatio(Color(0xFF7D9FFF), Color(0xFF2C2C2E)), 0.01)
    }

    @Test
    fun darkDecisionComesFromTheSurfaceLuminance() {
        assertTrue(Color(0xFF141218).isDark())
        assertTrue(Color(0xFF000000).isDark())
        assertFalse(Color(0xFFFFFBFE).isDark())
        assertFalse(Color.White.isDark())
    }

    @Test
    fun disabledButtonIsNeutralWithReadableText() {
        val customDark = Color(0xFF0F766E)
        for (accent in listOf(Color.Unspecified, customDark)) {
            val light = accentStyle(accent, dark = false)
            assertEquals(Color(0xFFE5E5EA), light.disabledFill)
            assertEquals(Color(0xFF636366), light.disabledText)
            val dark = accentStyle(accent, dark = true)
            assertEquals(Color(0xFF3A3A3C), dark.disabledFill)
            assertEquals(Color(0xFFAEAEB2), dark.disabledText)
        }
        val light = accentStyle(Color.Unspecified, dark = false)
        assertTrue(contrastRatio(light.disabledText, light.disabledFill) >= 3.0)
        assertTrue(contrastRatio(light.disabledText, Color.White) >= 3.0)
        val dark = accentStyle(Color.Unspecified, dark = true)
        assertTrue(contrastRatio(dark.disabledText, dark.disabledFill) >= 3.0)
        for (surface in darkSurfaces) assertTrue(contrastRatio(dark.disabledText, surface) >= 3.0)
        assertEquals(4.77, contrastRatio(light.disabledText, light.disabledFill), 0.01)
        assertEquals(5.13, contrastRatio(dark.disabledText, dark.disabledFill), 0.01)
        // The disabled button looks nothing like an enabled one with a dark custom accent.
        val teal = accentStyle(customDark, dark = true)
        assertTrue(teal.fill != teal.disabledFill && teal.text != teal.disabledText)
    }

    @Test
    fun footerTextIsReadable() {
        assertTrue(contrastRatio(SecondaryTextLight, Color.White) >= 4.5)
        for (surface in darkSurfaces) assertTrue(contrastRatio(SecondaryTextDark, surface) >= 4.5)
    }

    /** ConsentGate takes the client as built, so allowInsecureHttp passes through it unchanged. */
    @Test
    fun emulatorHostNeedsAllowInsecureHttp() {
        assertThrows(IllegalArgumentException::class.java) { ConsentClient("http://10.0.2.2:8080") { "oc_ct_1" } }
        ConsentClient("http://10.0.2.2:8080", allowInsecureHttp = true) { "oc_ct_1" }
        ConsentClient("http://10.0.2.2:8080", "oc_ct_1", allowInsecureHttp = true)
        ConsentClient("http://localhost:8080") { "oc_ct_1" }
    }
}
