/// The texts of `ConsentGate` and the document reader. Start from
/// [ConsentLabels.en] or [ConsentLabels.tr] and change what you need with
/// [copyWith]. [progress], [allAccepted], [version] and [acceptedVersion] hold
/// placeholders in braces.
final class ConsentLabels {
  const ConsentLabels({
    required this.locale,
    required this.title,
    required this.intro,
    required this.read,
    required this.reread,
    required this.readDone,
    required this.readFirst,
    required this.agree,
    required this.optional,
    required this.acceptAndClose,
    required this.scrollToEnd,
    required this.close,
    required this.submit,
    required this.submitting,
    required this.progress,
    required this.allAccepted,
    required this.version,
    required this.acceptedVersion,
    required this.loading,
    required this.loadingDocument,
    required this.errorTitle,
    required this.errorMessage,
    required this.documentErrorTitle,
    required this.retry,
    required this.saveError,
    required this.emptyTitle,
    required this.emptyMessage,
    required this.documentEmptyTitle,
    required this.documentEmptyMessage,
  });

  /// The language the labels are in, for upper-casing the version line and badge (`tr` gives İ).
  final String locale;

  final String title;

  final String intro;

  /// The Read button of a document not opened yet.
  final String read;

  /// The link that opens a document again.
  final String reread;

  /// The mark next to that link: "✓ Read".
  final String readDone;

  /// The hint under a locked box.
  final String readFirst;

  /// The checkbox label.
  final String agree;

  final String optional;

  /// The reader's button that ticks the box and closes.
  final String acceptAndClose;

  /// The reader's disabled button until the end of the text, when reading to the end is required.
  final String scrollToEnd;

  final String close;

  final String submit;

  final String submitting;

  /// The progress line: `{accepted}` of `{required}`.
  final String progress;

  /// The progress line once every required document is accepted: `{required}`.
  final String allAccepted;

  /// The version line: `{version}`.
  final String version;

  /// Added to the version line when an earlier version was accepted: `{version}`.
  final String acceptedVersion;

  /// The gate while the documents load.
  final String loading;

  /// The reader while the document loads.
  final String loadingDocument;

  final String errorTitle;

  final String errorMessage;

  /// The reader when the document could not be loaded.
  final String documentErrorTitle;

  final String retry;

  /// The banner above Continue when recording failed.
  final String saveError;

  final String emptyTitle;

  final String emptyMessage;

  final String documentEmptyTitle;

  final String documentEmptyMessage;

  /// English (the default).
  static const en = ConsentLabels(
    locale: 'en',
    title: 'Before you continue',
    intro: 'Please read and accept the following.',
    read: 'Read',
    reread: 'Read again',
    readDone: 'Read',
    readFirst: 'Open and read the text to accept it.',
    agree: 'I have read and accept this.',
    optional: 'Optional',
    acceptAndClose: 'Accept',
    scrollToEnd: 'Scroll to the end to accept',
    close: 'Close',
    submit: 'Continue',
    submitting: 'Saving…',
    progress: '{accepted} of {required} required accepted',
    allAccepted: 'All {required} required accepted',
    version: 'Version {version}',
    acceptedVersion: 'You accepted v{version}',
    loading: 'Loading documents…',
    loadingDocument: 'Loading…',
    errorTitle: 'We could not load the documents.',
    errorMessage: 'Check your connection and try again.',
    documentErrorTitle: 'We could not load this document.',
    retry: 'Try again',
    saveError: 'Your answers were not saved. Try again.',
    emptyTitle: 'Nothing to accept',
    emptyMessage: 'You have already accepted every document for this step.',
    documentEmptyTitle: 'This document has no text yet.',
    documentEmptyMessage: 'The publisher has not added text for this language.',
  );

  /// Turkish.
  static const tr = ConsentLabels(
    locale: 'tr',
    title: 'Devam etmeden önce',
    intro: 'Lütfen aşağıdaki metinleri okuyup onaylayın.',
    read: 'Oku',
    reread: 'Tekrar oku',
    readDone: 'Okundu',
    readFirst: 'Kabul etmek için metni açıp okuyun.',
    agree: 'Okudum, kabul ediyorum.',
    optional: 'İsteğe bağlı',
    acceptAndClose: 'Kabul ediyorum',
    scrollToEnd: 'Onaylamak için sonuna kadar kaydırın',
    close: 'Kapat',
    submit: 'Devam',
    submitting: 'Kaydediliyor…',
    progress: '{required} zorunlu metinden {accepted} tanesi kabul edildi',
    allAccepted: '{required} zorunlu metnin hepsi kabul edildi',
    version: 'Sürüm {version}',
    acceptedVersion: 'v{version} onaylanmıştı',
    loading: 'Metinler yükleniyor…',
    loadingDocument: 'Yükleniyor…',
    errorTitle: 'Metinler yüklenemedi.',
    errorMessage: 'Bağlantınızı kontrol edip tekrar deneyin.',
    documentErrorTitle: 'Bu metin yüklenemedi.',
    retry: 'Tekrar dene',
    saveError: 'Yanıtlarınız kaydedilemedi. Tekrar deneyin.',
    emptyTitle: 'Onaylanacak metin yok',
    emptyMessage: 'Bu adımdaki bütün metinleri zaten onayladınız.',
    documentEmptyTitle: 'Bu metin henüz eklenmedi.',
    documentEmptyMessage: 'Yayıncı bu dil için metin eklemedi.',
  );

  /// A copy with the given texts replaced.
  ConsentLabels copyWith({
    String? locale,
    String? title,
    String? intro,
    String? read,
    String? reread,
    String? readDone,
    String? readFirst,
    String? agree,
    String? optional,
    String? acceptAndClose,
    String? scrollToEnd,
    String? close,
    String? submit,
    String? submitting,
    String? progress,
    String? allAccepted,
    String? version,
    String? acceptedVersion,
    String? loading,
    String? loadingDocument,
    String? errorTitle,
    String? errorMessage,
    String? documentErrorTitle,
    String? retry,
    String? saveError,
    String? emptyTitle,
    String? emptyMessage,
    String? documentEmptyTitle,
    String? documentEmptyMessage,
  }) => ConsentLabels(
    locale: locale ?? this.locale,
    title: title ?? this.title,
    intro: intro ?? this.intro,
    read: read ?? this.read,
    reread: reread ?? this.reread,
    readDone: readDone ?? this.readDone,
    readFirst: readFirst ?? this.readFirst,
    agree: agree ?? this.agree,
    optional: optional ?? this.optional,
    acceptAndClose: acceptAndClose ?? this.acceptAndClose,
    scrollToEnd: scrollToEnd ?? this.scrollToEnd,
    close: close ?? this.close,
    submit: submit ?? this.submit,
    submitting: submitting ?? this.submitting,
    progress: progress ?? this.progress,
    allAccepted: allAccepted ?? this.allAccepted,
    version: version ?? this.version,
    acceptedVersion: acceptedVersion ?? this.acceptedVersion,
    loading: loading ?? this.loading,
    loadingDocument: loadingDocument ?? this.loadingDocument,
    errorTitle: errorTitle ?? this.errorTitle,
    errorMessage: errorMessage ?? this.errorMessage,
    documentErrorTitle: documentErrorTitle ?? this.documentErrorTitle,
    retry: retry ?? this.retry,
    saveError: saveError ?? this.saveError,
    emptyTitle: emptyTitle ?? this.emptyTitle,
    emptyMessage: emptyMessage ?? this.emptyMessage,
    documentEmptyTitle: documentEmptyTitle ?? this.documentEmptyTitle,
    documentEmptyMessage: documentEmptyMessage ?? this.documentEmptyMessage,
  );

  /// Upper-cases [s] for the label style, by the labels' language.
  String upper(String s) => locale.toLowerCase().startsWith('tr')
      ? s.replaceAll('i', 'İ').replaceAll('ı', 'I').toUpperCase()
      : s.toUpperCase();

  /// "1 of 2 required accepted", or "All 2 required accepted".
  String progressLine(int accepted, int required) => accepted >= required
      ? allAccepted.replaceAll('{required}', '$required')
      : progress
            .replaceAll('{accepted}', '$accepted')
            .replaceAll('{required}', '$required');

  /// "VERSION 4 · YOU ACCEPTED V3", upper-cased for the label style.
  String versionLine(int version, int? accepted) {
    var s = this.version.replaceAll('{version}', '$version');
    if (accepted != null && accepted != version) {
      s += ' · ${acceptedVersion.replaceAll('{version}', '$accepted')}';
    }
    return upper(s);
  }

  /// "VERSION 3 · ENGLISH" in the reader's header.
  String readerLine(int version, String language) {
    var s = this.version.replaceAll('{version}', '$version');
    final name = languageName(language, locale);
    if (name != null) s += ' · $name';
    return upper(s);
  }
}

/// The name of a language in the labels' language, for the common ones; null
/// for others (the reader then shows only the version).
String? languageName(String code, String locale) {
  final c = code.toLowerCase().split(RegExp('[-_]')).first;
  final tr = locale.toLowerCase().startsWith('tr');
  const en = {
    'en': 'English',
    'tr': 'Turkish',
    'de': 'German',
    'fr': 'French',
    'es': 'Spanish',
    'it': 'Italian',
    'nl': 'Dutch',
    'pt': 'Portuguese',
    'ar': 'Arabic',
    'ru': 'Russian',
  };
  const trNames = {
    'en': 'İngilizce',
    'tr': 'Türkçe',
    'de': 'Almanca',
    'fr': 'Fransızca',
    'es': 'İspanyolca',
    'it': 'İtalyanca',
    'nl': 'Felemenkçe',
    'pt': 'Portekizce',
    'ar': 'Arapça',
    'ru': 'Rusça',
  };
  return (tr ? trNames : en)[c];
}
