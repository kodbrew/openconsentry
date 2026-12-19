import Foundation

/// The texts of ``ConsentGate`` and the document reader. Start from ``en`` or ``tr`` and change what you
/// need, for another language too: `var l = ConsentLabels.en; l.submit = "Weiter"`.
///
/// In `progress`, `version` and `acceptedVersion` the numbers go in place of `%d` (in order), or `%1$d` and
/// `%2$d`.
public struct ConsentLabels: Hashable, Sendable {
    /// The language the labels are in, for upper-casing the version line and badge (`tr` gives İ).
    public var locale: String
    public var title: String
    public var intro: String
    /// The Read button of a document not opened yet.
    public var read: String
    /// The link that opens a document again.
    public var reread: String
    /// The mark next to that link: "✓ Read".
    public var readDone: String
    /// The hint under a locked box.
    public var readFirst: String
    /// The checkbox label.
    public var agree: String
    public var optional: String
    /// The reader's button that ticks the box and closes.
    public var acceptAndClose: String
    /// The reader's disabled button until the end of the text, when reading to the end is required.
    public var scrollToEnd: String
    public var close: String
    public var submit: String
    public var submitting: String
    /// The progress line: `%1$d` accepted of `%2$d` required.
    public var progress: String
    /// The version line: `%d` is the version.
    public var version: String
    /// Added to the version line when an earlier version was accepted: `%d` is that version.
    public var acceptedVersion: String
    /// The gate while the documents load.
    public var loading: String
    /// The reader while the document loads.
    public var loadingDocument: String
    public var errorTitle: String
    public var errorMessage: String
    /// The reader when the document could not be loaded.
    public var documentErrorTitle: String
    public var retry: String
    /// The banner above Continue when recording failed.
    public var saveError: String
    public var emptyTitle: String
    public var emptyMessage: String
    public var documentEmptyTitle: String
    public var documentEmptyMessage: String

    init(
        locale: String, title: String, intro: String, read: String, reread: String, readDone: String,
        readFirst: String, agree: String, optional: String, acceptAndClose: String, scrollToEnd: String,
        close: String, submit: String, submitting: String, progress: String,
        version: String, acceptedVersion: String, loading: String, loadingDocument: String,
        errorTitle: String, errorMessage: String, documentErrorTitle: String, retry: String, saveError: String,
        emptyTitle: String, emptyMessage: String, documentEmptyTitle: String, documentEmptyMessage: String
    ) {
        self.locale = locale
        self.title = title
        self.intro = intro
        self.read = read
        self.reread = reread
        self.readDone = readDone
        self.readFirst = readFirst
        self.agree = agree
        self.optional = optional
        self.acceptAndClose = acceptAndClose
        self.scrollToEnd = scrollToEnd
        self.close = close
        self.submit = submit
        self.submitting = submitting
        self.progress = progress
        self.version = version
        self.acceptedVersion = acceptedVersion
        self.loading = loading
        self.loadingDocument = loadingDocument
        self.errorTitle = errorTitle
        self.errorMessage = errorMessage
        self.documentErrorTitle = documentErrorTitle
        self.retry = retry
        self.saveError = saveError
        self.emptyTitle = emptyTitle
        self.emptyMessage = emptyMessage
        self.documentEmptyTitle = documentEmptyTitle
        self.documentEmptyMessage = documentEmptyMessage
    }

    /// English (the default).
    public static let en = ConsentLabels(
        locale: "en",
        title: "Before you continue",
        intro: "Please read and accept the following.",
        read: "Read",
        reread: "Read again",
        readDone: "Read",
        readFirst: "Open and read the text to accept it.",
        agree: "I have read and accept this.",
        optional: "Optional",
        acceptAndClose: "Accept",
        scrollToEnd: "Scroll to the end to accept",
        close: "Close",
        submit: "Continue",
        submitting: "Saving…",
        progress: "%1$d of %2$d required accepted",
        version: "Version %d",
        acceptedVersion: "You accepted v%d",
        loading: "Loading documents…",
        loadingDocument: "Loading…",
        errorTitle: "We could not load the documents.",
        errorMessage: "Check your connection and try again.",
        documentErrorTitle: "We could not load this document.",
        retry: "Try again",
        saveError: "Your answers were not saved. Try again.",
        emptyTitle: "Nothing to accept",
        emptyMessage: "You have already accepted every document for this step.",
        documentEmptyTitle: "This document has no text yet.",
        documentEmptyMessage: "The publisher has not added text for this language."
    )

    /// Turkish.
    public static let tr = ConsentLabels(
        locale: "tr",
        title: "Devam etmeden önce",
        intro: "Lütfen aşağıdaki metinleri okuyup kabul edin.",
        read: "Oku",
        reread: "Tekrar oku",
        readDone: "Okundu",
        readFirst: "Kabul etmek için metni açıp okuyun.",
        agree: "Okudum, kabul ediyorum.",
        optional: "İsteğe bağlı",
        acceptAndClose: "Kabul ediyorum",
        scrollToEnd: "Kabul etmek için sonuna kadar kaydırın",
        close: "Kapat",
        submit: "Devam",
        submitting: "Kaydediliyor…",
        progress: "%2$d zorunlu metinden %1$d tanesi kabul edildi",
        version: "Sürüm %d",
        acceptedVersion: "v%d kabul edilmişti",
        loading: "Metinler yükleniyor…",
        loadingDocument: "Yükleniyor…",
        errorTitle: "Metinler yüklenemedi.",
        errorMessage: "Bağlantınızı kontrol edip tekrar deneyin.",
        documentErrorTitle: "Bu metin yüklenemedi.",
        retry: "Tekrar dene",
        saveError: "Yanıtlarınız kaydedilemedi. Tekrar deneyin.",
        emptyTitle: "Kabul edilecek metin yok",
        emptyMessage: "Bu adımdaki bütün metinleri zaten kabul ettiniz.",
        documentEmptyTitle: "Bu metin henüz eklenmedi.",
        documentEmptyMessage: "Yayıncı bu dil için metin eklemedi."
    )
}

extension ConsentLabels {
    var localeValue: Locale { Locale(identifier: locale) }

    func upper(_ s: String) -> String { s.uppercased(with: localeValue) }

    func progressLine(accepted: Int, required: Int) -> String {
        formatLabel(progress, accepted, required)
    }

    /// "VERSION 4 · YOU ACCEPTED V3", upper-cased for the label style.
    func versionLine(_ version: Int, accepted: Int?) -> String {
        var s = formatLabel(self.version, version)
        if let accepted, accepted != version {
            s += " · " + formatLabel(acceptedVersion, accepted)
        }
        return upper(s)
    }

    /// "VERSION 3 · ENGLISH" in the reader's header.
    func readerLine(_ version: Int, language: String) -> String {
        var s = formatLabel(self.version, version)
        if !language.isEmpty, let name = localeValue.localizedString(forLanguageCode: language) {
            s += " · " + name
        }
        return upper(s)
    }
}

/// Puts the numbers in place of `%1$d`, `%2$d` and so on, and of each `%d` in order. Anything else is
/// left as written: unlike `String(format:)`, a label with another placeholder (`%@`, say) never crashes.
func formatLabel(_ template: String, _ numbers: Int...) -> String {
    var s = template
    for (i, n) in numbers.enumerated() {
        s = s.replacingOccurrences(of: "%\(i + 1)$d", with: String(n))
    }
    var out = ""
    var rest = Substring(s)
    var next = 0
    while let r = rest.range(of: "%d"), next < numbers.count {
        out += rest[..<r.lowerBound] + String(numbers[next])
        next += 1
        rest = rest[r.upperBound...]
    }
    return out + rest
}
