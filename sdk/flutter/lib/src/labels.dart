/// The texts of `ConsentGate`. Start from [ConsentLabels.en] or
/// [ConsentLabels.tr] and change what you need with [copyWith].
final class ConsentLabels {
  const ConsentLabels({
    required this.title,
    required this.intro,
    required this.read,
    required this.reread,
    required this.readFirst,
    required this.agree,
    required this.optional,
    required this.acceptAndClose,
    required this.scrollToEnd,
    required this.close,
    required this.submit,
    required this.submitting,
    required this.loading,
    required this.error,
    required this.retry,
  });

  final String title;
  final String intro;
  final String read;
  final String reread;
  final String readFirst;
  final String agree;
  final String optional;
  final String acceptAndClose;
  final String scrollToEnd;
  final String close;
  final String submit;
  final String submitting;
  final String loading;
  final String error;
  final String retry;

  /// English (the default).
  static const en = ConsentLabels(
    title: 'Before you continue',
    intro: 'Please read and accept the following.',
    read: 'Read',
    reread: 'Read again',
    readFirst: 'Open and read the text to accept it.',
    agree: 'I have read and accept this.',
    optional: 'Optional',
    acceptAndClose: 'Accept',
    scrollToEnd: 'Scroll to the end to accept',
    close: 'Close',
    submit: 'Continue',
    submitting: 'Saving…',
    loading: 'Loading…',
    error:
        'We could not load the documents. Check your connection and try again.',
    retry: 'Try again',
  );

  /// Turkish.
  static const tr = ConsentLabels(
    title: 'Devam etmeden önce',
    intro: 'Lütfen aşağıdaki metinleri okuyup onaylayın.',
    read: 'Oku',
    reread: 'Tekrar oku',
    readFirst: 'Onaylamak için metni açıp okuyun.',
    agree: 'Okudum, kabul ediyorum.',
    optional: 'İsteğe bağlı',
    acceptAndClose: 'Kabul ediyorum',
    scrollToEnd: 'Onaylamak için sonuna kadar kaydırın',
    close: 'Kapat',
    submit: 'Devam et',
    submitting: 'Kaydediliyor…',
    loading: 'Yükleniyor…',
    error: 'Metinler yüklenemedi. Bağlantınızı kontrol edip tekrar deneyin.',
    retry: 'Tekrar dene',
  );

  /// A copy with the given texts replaced.
  ConsentLabels copyWith({
    String? title,
    String? intro,
    String? read,
    String? reread,
    String? readFirst,
    String? agree,
    String? optional,
    String? acceptAndClose,
    String? scrollToEnd,
    String? close,
    String? submit,
    String? submitting,
    String? loading,
    String? error,
    String? retry,
  }) => ConsentLabels(
    title: title ?? this.title,
    intro: intro ?? this.intro,
    read: read ?? this.read,
    reread: reread ?? this.reread,
    readFirst: readFirst ?? this.readFirst,
    agree: agree ?? this.agree,
    optional: optional ?? this.optional,
    acceptAndClose: acceptAndClose ?? this.acceptAndClose,
    scrollToEnd: scrollToEnd ?? this.scrollToEnd,
    close: close ?? this.close,
    submit: submit ?? this.submit,
    submitting: submitting ?? this.submitting,
    loading: loading ?? this.loading,
    error: error ?? this.error,
    retry: retry ?? this.retry,
  );
}
