import Foundation

/// The texts of ``ConsentGate``. Start from ``en`` or ``tr`` and change what you need.
public struct ConsentLabels: Hashable, Sendable {
    public var title: String
    public var intro: String
    public var read: String
    public var reread: String
    public var readFirst: String
    public var agree: String
    public var optional: String
    public var acceptAndClose: String
    public var scrollToEnd: String
    public var close: String
    public var submit: String
    public var submitting: String
    public var loading: String
    public var error: String
    public var retry: String

    public init(
        title: String, intro: String, read: String, reread: String, readFirst: String, agree: String,
        optional: String, acceptAndClose: String, scrollToEnd: String, close: String, submit: String,
        submitting: String, loading: String, error: String, retry: String
    ) {
        self.title = title
        self.intro = intro
        self.read = read
        self.reread = reread
        self.readFirst = readFirst
        self.agree = agree
        self.optional = optional
        self.acceptAndClose = acceptAndClose
        self.scrollToEnd = scrollToEnd
        self.close = close
        self.submit = submit
        self.submitting = submitting
        self.loading = loading
        self.error = error
        self.retry = retry
    }

    /// English (the default).
    public static let en = ConsentLabels(
        title: "Before you continue",
        intro: "Please read and accept the following.",
        read: "Read",
        reread: "Read again",
        readFirst: "Open and read the text to accept it.",
        agree: "I have read and accept this.",
        optional: "Optional",
        acceptAndClose: "Accept",
        scrollToEnd: "Scroll to the end to accept",
        close: "Close",
        submit: "Continue",
        submitting: "Saving…",
        loading: "Loading…",
        error: "We could not load the documents. Check your connection and try again.",
        retry: "Try again"
    )

    /// Turkish.
    public static let tr = ConsentLabels(
        title: "Devam etmeden önce",
        intro: "Lütfen aşağıdaki metinleri okuyup onaylayın.",
        read: "Oku",
        reread: "Tekrar oku",
        readFirst: "Onaylamak için metni açıp okuyun.",
        agree: "Okudum, kabul ediyorum.",
        optional: "İsteğe bağlı",
        acceptAndClose: "Kabul ediyorum",
        scrollToEnd: "Onaylamak için sonuna kadar kaydırın",
        close: "Kapat",
        submit: "Devam et",
        submitting: "Kaydediliyor…",
        loading: "Yükleniyor…",
        error: "Metinler yüklenemedi. Bağlantınızı kontrol edip tekrar deneyin.",
        retry: "Tekrar dene"
    )
}
