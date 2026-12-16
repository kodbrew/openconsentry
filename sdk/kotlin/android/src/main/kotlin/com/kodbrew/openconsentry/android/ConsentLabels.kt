package com.kodbrew.openconsentry.android

/**
 * The texts of [ConsentGate]. Start from [En] or [Tr] and change what you
 * need, for example `ConsentLabels.En.copy(submit = "Next")`.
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
) {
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
            error = "We could not load the documents. Check your connection and try again.",
            retry = "Try again",
        )

        /** Turkish. */
        @JvmField
        public val Tr: ConsentLabels = ConsentLabels(
            title = "Devam etmeden önce",
            intro = "Lütfen aşağıdaki metinleri okuyup onaylayın.",
            read = "Oku",
            reread = "Tekrar oku",
            readFirst = "Onaylamak için metni açıp okuyun.",
            agree = "Okudum, kabul ediyorum.",
            optional = "İsteğe bağlı",
            acceptAndClose = "Kabul ediyorum",
            scrollToEnd = "Onaylamak için sonuna kadar kaydırın",
            close = "Kapat",
            submit = "Devam et",
            submitting = "Kaydediliyor…",
            loading = "Yükleniyor…",
            error = "Metinler yüklenemedi. Bağlantınızı kontrol edip tekrar deneyin.",
            retry = "Tekrar dene",
        )
    }
}
