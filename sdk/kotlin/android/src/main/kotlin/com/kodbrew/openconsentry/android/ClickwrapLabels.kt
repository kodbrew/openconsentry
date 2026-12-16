package com.kodbrew.openconsentry.android

/**
 * The texts of [ClickwrapFooter] and of the document reader. Start from [En]
 * or [Tr] and change what you need, for example
 * `ClickwrapLabels.En.copy(text = "By tapping {action} you accept {docs}.")`.
 *
 * @property text The sentence. `{action}` becomes the button's label and `{docs}` the document links.
 * @property and The word between the last two documents, with its spaces: " and ".
 * @property close The reader's close button.
 */
public data class ClickwrapLabels(
    val text: String,
    val and: String,
    val close: String,
) {
    public companion object {
        /** English (the default). */
        @JvmField
        public val En: ClickwrapLabels = ClickwrapLabels(
            text = "By tapping {action} you agree to {docs}.",
            and = " and ",
            close = "Close",
        )

        /** Turkish. */
        @JvmField
        public val Tr: ClickwrapLabels = ClickwrapLabels(
            text = "{action} düğmesine dokunarak {docs} metinlerini kabul etmiş olursunuz.",
            and = " ve ",
            close = "Kapat",
        )
    }
}

/** A piece of the footer sentence: plain text, or the link to document [index]. */
internal sealed interface ClickwrapPart {
    data class Text(val text: String) : ClickwrapPart

    data class Link(val index: Int, val text: String) : ClickwrapPart
}

/**
 * Splits [template] into text and links: `{action}` becomes [action] and
 * `{docs}` the [names] joined as "A", "A and B" or "A, B and C", each one a link.
 */
internal fun clickwrapParts(template: String, action: String, names: List<String>, and: String): List<ClickwrapPart> {
    val out = mutableListOf<ClickwrapPart>()
    fun text(t: String) {
        if (t.isEmpty()) return
        val last = out.lastOrNull()
        if (last is ClickwrapPart.Text) out[out.size - 1] = ClickwrapPart.Text(last.text + t) else out.add(ClickwrapPart.Text(t))
    }
    val token = Regex("\\{action\\}|\\{docs\\}")
    var at = 0
    for (m in token.findAll(template)) {
        text(template.substring(at, m.range.first))
        if (m.value == "{action}") {
            text(action)
        } else {
            names.forEachIndexed { i, name ->
                if (i > 0) text(if (i == names.size - 1) and else ", ")
                out.add(ClickwrapPart.Link(i, name))
            }
        }
        at = m.range.last + 1
    }
    text(template.substring(at))
    return out
}
