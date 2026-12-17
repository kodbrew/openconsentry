package com.kodbrew.openconsentry.android

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.unit.dp

// The line icons of the design (24 × 24 grid, round caps), drawn in the
// colour the caller tints them with. No icon library is needed.

private fun icon(name: String, stroke: Float, vararg paths: String): ImageVector {
    val b = ImageVector.Builder(name, 24.dp, 24.dp, 24f, 24f)
    for (p in paths) {
        b.addPath(
            pathData = addPathNodes(p),
            fill = null,
            stroke = SolidColor(Color.Black),
            strokeLineWidth = stroke,
            strokeLineCap = StrokeCap.Round,
            strokeLineJoin = StrokeJoin.Round,
        )
    }
    return b.build()
}

/** A circle of radius [r] around ([cx], [cy]) as path data. */
private fun circle(cx: Float, cy: Float, r: Float) =
    "M${cx - r},${cy}a$r,$r 0 1,0 ${2 * r},0a$r,$r 0 1,0 ${-2 * r},0"

internal object OcIcons {
    val Document = icon("document", 2f, "M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9z", "M14 3v6h6M8 13h8M8 17h5")
    val Chevron = icon("chevron", 2f, "M9 6l6 6-6 6")
    val Check = icon("check", 3.2f, "M5 12.5l4.5 4.5L19 7.5")
    val CheckThin = icon("check-thin", 2.4f, "M5 12.5l4.5 4.5L19 7.5")
    val Lock = icon("lock", 2.6f, "M7,11h10a2,2 0 0 1 2,2v6a2,2 0 0 1 -2,2h-10a2,2 0 0 1 -2,-2v-6a2,2 0 0 1 2,-2z", "M8 11V8a4 4 0 0 1 8 0v3")
    val Info = icon("info", 2f, circle(12f, 12f, 9f), "M12 11v5M12 8h.01")
    val Close = icon("close", 2.2f, "M6 6l12 12M18 6L6 18")
    val Alert = icon("alert", 2.2f, circle(12f, 12f, 9f), "M12 7.5v5.5M12 16.5h.01")
    val Reload = icon("reload", 2.2f, "M20 12a8 8 0 1 1-2.34-5.66", "M20 4v5h-5")
    val Done = icon("done", 2.2f, circle(12f, 12f, 9f), "M8 12.5l2.8 2.8L16.5 9.5")
    val Inbox = icon("inbox", 2f, "M4 13l2.5-7h11L20 13v6H4z", "M4 13h4.5l1 2h5l1-2H20")
}
