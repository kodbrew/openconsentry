package com.kodbrew.openconsentry.android

/**
 * The texts of [ConsentGate] and the reader. Start from [En] or [Tr] and
 * change what you need, for example `ConsentLabels.En.copy(submit = "Next")`.
 * `{accepted}`, `{required}` and `{version}` are replaced with numbers.
 *
 * @property read The Read button of a document not read yet.
 * @property reread The link that opens a read document again.
 * @property readFirst The hint under a locked checkbox.
 * @property agree The checkbox label.
 * @property acceptAndClose The reader's Accept button, which ticks the box and closes.
 * @property scrollToEnd The reader's button until the end of the text was reached, when that is required.
 * @property loading The reader while it fetches a document.
 * @property error The title when the gate's documents cannot be loaded; [errorDetail] goes below it.
 * @property readDone The "✓ Read" mark next to [reread].
 * @property progress The gate's progress line, for example "1 of 2 required accepted".
 * @property allAccepted The progress line once every required box is ticked, for example "2 of 2 required accepted".
 * @property loadingDocuments The gate while it checks.
 * @property saveError The banner above Continue when the answers could not be saved.
 * @property version The version line of a document; [acceptedVersion] follows it when an earlier
 *   version was accepted.
 * @property emptyTitle The gate when nothing is left to accept; [emptyDetail] goes below it.
 * @property documentError The reader when a document cannot be loaded.
 * @property documentEmpty The reader for a document without text; [documentEmptyDetail] goes below it.
 */
public data class ConsentLabels(
    val title: String,
    val intro: String,
    val read: String,
    val reread: String,
    val readFirst: String,
    val agree: String,
    val optional: String,
    val acceptAndClose: String,
    val scrollToEnd: String,
    val close: String,
    val submit: String,
    val submitting: String,
    val loading: String,
    val error: String,
    val retry: String,
    val readDone: String = "Read",
    val progress: String = "{accepted} of {required} required accepted",
    val allAccepted: String = "{accepted} of {required} required accepted",
    val loadingDocuments: String = "Loading documents…",
    val errorDetail: String = "Check your connection and try again.",
    val saveError: String = "Your answers were not saved. Try again.",
    val version: String = "Version {version}",
    val acceptedVersion: String = "You accepted v{version}",
    val emptyTitle: String = "Nothing to accept",
    val emptyDetail: String = "You have already accepted every document for this step.",
    val documentError: String = "We could not load this document.",
    val documentEmpty: String = "This document has no text yet.",
    val documentEmptyDetail: String = "The publisher has not added text for this language.",
) {
    internal fun progressText(accepted: Int, required: Int): String =
        (if (accepted >= required) allAccepted else progress)
            .replace("{accepted}", accepted.toString())
            .replace("{required}", required.toString())

    internal fun versionText(version: Int): String = this.version.replace("{version}", version.toString())

    internal fun acceptedText(version: Int): String = acceptedVersion.replace("{version}", version.toString())

    public companion object {
        /** English (the default). */
        @JvmField
        public val En: ConsentLabels = ConsentLabels(
            title = "Before you continue",
            intro = "Please read and accept the following.",
            read = "Read",
            reread = "Read again",
            readFirst = "Open and read the text to accept it.",
            agree = "I have read and accept this.",
            optional = "Optional",
            acceptAndClose = "Accept",
            scrollToEnd = "Scroll to the end to accept",
            close = "Close",
            submit = "Continue",
            submitting = "Saving…",
            loading = "Loading…",
            error = "We could not load the documents.",
            retry = "Try again",
        )

        /** Turkish. */
        @JvmField
        public val Tr: ConsentLabels = ConsentLabels(
            title = "Devam etmeden önce",
            intro = "Lütfen aşağıdaki metinleri okuyup kabul edin.",
            read = "Oku",
            reread = "Tekrar oku",
            readFirst = "Kabul etmek için metni açıp okuyun.",
            agree = "Okudum, kabul ediyorum.",
            optional = "İsteğe bağlı",
            acceptAndClose = "Kabul ediyorum",
            scrollToEnd = "Kabul etmek için sonuna kadar kaydırın",
            close = "Kapat",
            submit = "Devam",
            submitting = "Kaydediliyor…",
            loading = "Yükleniyor…",
            error = "Metinler yüklenemedi.",
            retry = "Tekrar dene",
            readDone = "Okundu",
            progress = "{required} zorunlu metinden {accepted} tanesi kabul edildi",
            allAccepted = "{required} zorunlu metinden {accepted} tanesi kabul edildi",
            loadingDocuments = "Metinler yükleniyor…",
            errorDetail = "Bağlantınızı kontrol edip tekrar deneyin.",
            saveError = "Yanıtlarınız kaydedilemedi. Tekrar deneyin.",
            version = "Sürüm {version}",
            acceptedVersion = "v{version} kabul edilmişti",
            emptyTitle = "Kabul edilecek metin yok",
            emptyDetail = "Bu adımdaki bütün metinleri zaten kabul ettiniz.",
            documentError = "Bu metin yüklenemedi.",
            documentEmpty = "Bu metin henüz eklenmedi.",
            documentEmptyDetail = "Yayıncı bu dil için metin eklemedi.",
        )
    }
}
