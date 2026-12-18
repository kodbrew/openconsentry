/**
 * The texts of the consent gate and the document reader, shared by the React
 * and React Native SDKs (`@openconsentry/react/labels`). Start from
 * `labelsEn` or `labelsTr` and override what you need.
 */
export interface ConsentLabels {
  /** The labels' language, for upper-casing the version line and badge (`tr` gives İ) and naming the reader's language. */
  locale: string
  title: string
  intro: string
  /** The Read button of a document not opened yet. */
  read: string
  /** The link that opens a document again. */
  reread: string
  /** The mark next to that link: "✓ Read". */
  readDone: string
  /** The hint under a locked box. */
  readFirst: string
  /** The checkbox label. */
  agree: string
  /** The badge of an optional document. */
  optional: string
  /** The reader's button that ticks the box and closes. */
  acceptAndClose: string
  /** The reader's disabled button until the end of the text, when reading to the end is required. */
  scrollToEnd: string
  /** The reader's close button. */
  close: string
  submit: string
  submitting: string
  /** The progress line: "1 of 2 required accepted". */
  progress: (accepted: number, required: number) => string
  /** The progress line once every required document is accepted: "2 of 2 required accepted". */
  allAccepted: (required: number) => string
  /** The version line: "Version 4". */
  version: (version: number) => string
  /** Added to the version line when an earlier version was accepted: "You accepted v3". */
  acceptedVersion: (version: number) => string
  /** The gate while the documents load. */
  loading: string
  /** The reader while the document loads. */
  loadingDocument: string
  /** The title of the gate's error state. */
  error: string
  /** The text under an error title. */
  errorMessage: string
  /** The reader's error title. */
  documentErrorTitle: string
  retry: string
  /** The banner above Continue when recording failed. */
  saveError: string
  emptyTitle: string
  emptyMessage: string
  documentEmptyTitle: string
  documentEmptyMessage: string
}

export const labelsEn: ConsentLabels = {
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
  progress: (n, m) => `${n} of ${m} required accepted`,
  allAccepted: (m) => `${m} of ${m} required accepted`,
  version: (v) => `Version ${v}`,
  acceptedVersion: (v) => `You accepted v${v}`,
  loading: 'Loading documents…',
  loadingDocument: 'Loading…',
  error: 'We could not load the documents.',
  errorMessage: 'Check your connection and try again.',
  documentErrorTitle: 'We could not load this document.',
  retry: 'Try again',
  saveError: 'Your answers were not saved. Try again.',
  emptyTitle: 'Nothing to accept',
  emptyMessage: 'You have already accepted every document for this step.',
  documentEmptyTitle: 'This document has no text yet.',
  documentEmptyMessage: 'The publisher has not added text for this language.',
}

export const labelsTr: ConsentLabels = {
  locale: 'tr',
  title: 'Devam etmeden önce',
  intro: 'Lütfen aşağıdaki metinleri okuyup kabul edin.',
  read: 'Oku',
  reread: 'Tekrar oku',
  readDone: 'Okundu',
  readFirst: 'Kabul etmek için metni açıp okuyun.',
  agree: 'Okudum, kabul ediyorum.',
  optional: 'İsteğe bağlı',
  acceptAndClose: 'Kabul ediyorum',
  scrollToEnd: 'Kabul etmek için sonuna kadar kaydırın',
  close: 'Kapat',
  submit: 'Devam',
  submitting: 'Kaydediliyor…',
  progress: (n, m) => `${m} zorunlu metinden ${n} tanesi kabul edildi`,
  allAccepted: (m) => `${m} zorunlu metinden ${m} tanesi kabul edildi`,
  version: (v) => `Sürüm ${v}`,
  acceptedVersion: (v) => `v${v} kabul edilmişti`,
  loading: 'Metinler yükleniyor…',
  loadingDocument: 'Yükleniyor…',
  error: 'Metinler yüklenemedi.',
  errorMessage: 'Bağlantınızı kontrol edip tekrar deneyin.',
  documentErrorTitle: 'Bu metin yüklenemedi.',
  retry: 'Tekrar dene',
  saveError: 'Yanıtlarınız kaydedilemedi. Tekrar deneyin.',
  emptyTitle: 'Kabul edilecek metin yok',
  emptyMessage: 'Bu adımdaki bütün metinleri zaten kabul ettiniz.',
  documentEmptyTitle: 'Bu metin henüz eklenmedi.',
  documentEmptyMessage: 'Yayıncı bu dil için metin eklemedi.',
}

/**
 * The built-in labels for a language: Turkish for `tr` (and `tr-…`), English
 * for anything else. The gate starts from these when it has a `language`.
 */
export function labelsFor(language?: string): ConsentLabels {
  return /^tr(-|$)/i.test(language ?? '') ? labelsTr : labelsEn
}

/** "VERSION 4 · YOU ACCEPTED V3", upper-cased in the labels' language. */
export function versionLine(l: ConsentLabels, version: number, accepted?: number): string {
  let s = l.version(version)
  if (accepted !== undefined && accepted !== version) s += ' · ' + l.acceptedVersion(accepted)
  return upper(l, s)
}

/** "VERSION 3 · ENGLISH" in the reader's header. */
export function readerLine(l: ConsentLabels, version: number, language: string): string {
  let s = l.version(version)
  const name = languageName(l.locale, language)
  if (name) s += ' · ' + name
  return upper(l, s)
}

export function upper(l: ConsentLabels, s: string): string {
  try {
    return s.toLocaleUpperCase(l.locale || undefined)
  } catch {
    return s.toUpperCase()
  }
}

function languageName(locale: string, code: string): string {
  if (!code) return ''
  try {
    const D = (Intl as { DisplayNames?: new (l: string[], o: { type: 'language' }) => { of(c: string): string | undefined } }).DisplayNames
    if (D) return new D([locale || 'en'], { type: 'language' }).of(code) ?? code
  } catch {
    // an unknown code or an old engine
  }
  return code
}
