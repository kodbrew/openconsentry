package com.kodbrew.openconsentry

/**
 * What one customer saw around a purchase button in this app session: which
 * documents were shown as links next to it, and which they opened. A
 * [ConsentClient] owns one ([ConsentClient.clickwrap]); the SDK's document
 * reader and footer write to it and [ConsentClient.recordClickwrap] reads it.
 * You rarely call it yourself, unless you build your own footer or reader.
 *
 * It is safe to use from any thread.
 */
public class ClickwrapSession {
    private val opened = LinkedHashSet<String>()
    private val shown = HashSet<String>()

    /** Keys of the documents opened in the SDK's reader, in the order first opened. */
    public val openedDocuments: Set<String>
        get() = synchronized(this) { LinkedHashSet(opened) }

    /** Notes that the customer opened [document] (a key) in a reader. */
    public fun markOpened(document: String) {
        synchronized(this) { opened.add(document) }
    }

    /**
     * Notes that [documents] (keys) were all laid out as links next to the
     * button. Call it only once they were actually on screen together.
     */
    public fun markLinksShown(documents: Collection<String>) {
        synchronized(this) { shown.addAll(documents) }
    }

    /** True when every one of [documents] (keys) was shown as a link, and there is at least one. */
    public fun linksShown(documents: Collection<String>): Boolean =
        synchronized(this) { documents.isNotEmpty() && shown.containsAll(documents) }

    /** Forgets everything, for example when another customer signs in on the same client. */
    public fun reset() {
        synchronized(this) {
            opened.clear()
            shown.clear()
        }
    }

    /** The presentation to send for accepting [documents] with a button labelled [actionLabel] on [surface]. */
    public fun presentation(documents: List<ConsentDocument>, actionLabel: String, surface: String): Presentation {
        val keys = documents.map { it.document }
        val openedNow = openedDocuments
        return Presentation(
            method = Presentation.CLICKWRAP,
            actionLabel = actionLabel,
            surface = surface,
            linksShown = linksShown(keys),
            // The server accepts only keys among the recorded documents.
            openedDocuments = keys.filter { it in openedNow },
        )
    }
}
