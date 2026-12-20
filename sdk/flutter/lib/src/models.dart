// Every value the API sends from a fixed list is an extension type over its
// string: it compares by value, and a value the SDK does not know still
// decodes. The values the SDK only sends are enums. On both, `.value` is what
// goes over the wire.

/// The answer of a gate: [Decision.allow] or [Decision.consentRequired].
///
/// A value the SDK does not know still decodes, and is never `allow`.
extension type const Decision(String value) {
  static const allow = Decision('allow');
  static const consentRequired = Decision('consent_required');
}

/// The category of a document: whether it may be accepted with a purchase
/// button ([ConsentClient.recordClickwrap]). Only contracts and notices may.
extension type const DocumentCategory(String value) {
  /// Explicit consent, for example marketing. Never accepted with a purchase
  /// button.
  static const consent = DocumentCategory('consent');

  /// A contract, such as terms of use. May be accepted with a purchase button.
  static const contract = DocumentCategory('contract');

  /// A notice, such as a privacy notice. Acknowledged, and may be shown with a
  /// purchase button.
  static const notice = DocumentCategory('notice');
}

/// Where the person stands with a document.
extension type const DocumentStatus(String value) {
  static const missing = DocumentStatus('missing');
  static const outdated = DocumentStatus('outdated');
  static const accepted = DocumentStatus('accepted');
  static const declined = DocumentStatus('declined');
  static const withdrawn = DocumentStatus('withdrawn');
}

/// Whether a gate result came from a live or a test token.
extension type const GateMode(String value) {
  static const live = GateMode('live');
  static const test = GateMode('test');
}

/// What a recorded event did.
extension type const EventAction(String value) {
  static const accepted = EventAction('accepted');
  static const declined = EventAction('declined');
  static const withdrawn = EventAction('withdrawn');
}

/// What to record for a document.
enum DecisionAction {
  accept('accept'),
  decline('decline');

  const DecisionAction(this.value);

  /// What goes over the wire.
  final String value;
}

/// How the decisions were asked for.
enum PresentationMethod {
  /// A form where each document is accepted on its own, such as the gate.
  explicit('explicit'),

  /// A purchase button with the documents linked next to it.
  clickwrap('clickwrap');

  const PresentationMethod(this.value);

  /// What goes over the wire.
  final String value;
}

/// A document version as shown to the person.
final class ConsentDocument {
  const ConsentDocument({
    required this.document,
    required this.documentId,
    required this.name,
    required this.kind,
    this.category = DocumentCategory.consent,
    required this.required,
    required this.status,
    required this.versionId,
    required this.version,
    required this.effectiveAt,
    required this.publishedAt,
    required this.backdated,
    required this.language,
    required this.title,
    this.bodyHtml,
    required this.sha256,
    this.acceptedVersion,
    this.publicUrl,
    this.versions,
    this.theme,
  });

  final String document;
  final String documentId;
  final String name;
  final String kind;

  /// [DocumentCategory.consent], [DocumentCategory.contract] or
  /// [DocumentCategory.notice]. A document without one counts as consent.
  final DocumentCategory category;
  final bool required;

  final DocumentStatus status;
  final String versionId;
  final int version;

  /// When the version took effect, RFC 3339.
  final String? effectiveAt;

  /// When the version was published, by the server clock. RFC 3339.
  final String? publishedAt;

  /// True when [effectiveAt] is more than a minute before [publishedAt]: the
  /// text of an earlier system.
  final bool backdated;
  final String language;
  final String title;

  /// HTML sanitized by the server.
  final String? bodyHtml;
  final String sha256;
  final int? acceptedVersion;

  /// The document's public web page, or null when its public link is off or the server has neither OC_PUBLIC_URL nor OC_PUBLIC_DOCS_URL.
  final String? publicUrl;

  /// The versions in effect, newest first. Present only on
  /// [ConsentClient.getDocument].
  final List<DocumentVersion>? versions;

  /// The workspace's appearance. Present only on [ConsentClient.getDocument].
  final WorkspaceTheme? theme;

  factory ConsentDocument.fromJson(Map<String, dynamic> json) =>
      ConsentDocument(
        document: json['document'] as String,
        documentId: json['document_id'] as String,
        name: json['name'] as String,
        kind: json['kind'] as String,
        category: DocumentCategory(
          json['category'] as String? ?? DocumentCategory.consent.value,
        ),
        required: json['required'] as bool,
        status: DocumentStatus(json['status'] as String),
        versionId: json['version_id'] as String,
        version: (json['version'] as num).toInt(),
        effectiveAt: json['effective_at'] as String?,
        publishedAt: json['published_at'] as String?,
        backdated: json['backdated'] as bool,
        language: json['language'] as String,
        title: json['title'] as String,
        bodyHtml: json['body_html'] as String?,
        sha256: json['sha256'] as String,
        acceptedVersion: (json['accepted_version'] as num?)?.toInt(),
        publicUrl: json['public_url'] as String?,
        versions: json['versions'] == null
            ? null
            : List.unmodifiable(
                (json['versions'] as List<dynamic>).map(
                  (e) => DocumentVersion.fromJson(e as Map<String, dynamic>),
                ),
              ),
        theme: WorkspaceTheme.tryParse(json['theme']),
      );
}

/// One version of a document that is in effect, and its languages.
final class DocumentVersion {
  const DocumentVersion({
    required this.version,
    required this.effectiveAt,
    required this.languages,
  });

  final int version;

  /// When the version took effect, RFC 3339.
  final String? effectiveAt;

  /// Language codes of the version's texts.
  final List<String> languages;

  factory DocumentVersion.fromJson(Map<String, dynamic> json) =>
      DocumentVersion(
        version: (json['version'] as num).toInt(),
        effectiveAt: json['effective_at'] as String?,
        languages: List.unmodifiable(
          (json['languages'] as List<dynamic>? ?? const []).cast<String>(),
        ),
      );
}

/// The answer to a gate check.
final class GateResult {
  const GateResult({
    required this.decision,
    required this.gate,
    required this.customer,
    required this.mode,
    required this.language,
    required this.pending,
    required this.optionalPending,
    required this.documents,
    required this.checkedAt,
    this.theme,
    this.requireScrollToEnd = false,
  });

  final Decision decision;
  final String gate;
  final String customer;

  final GateMode mode;
  final String language;
  final List<ConsentDocument> pending;
  final List<ConsentDocument> optionalPending;
  final List<ConsentDocument> documents;

  /// RFC 3339.
  final String checkedAt;

  /// The workspace's appearance (only the values set in the panel), or null
  /// from an older server.
  final WorkspaceTheme? theme;

  /// The gate's setting: a document's box unlocks only once its text was
  /// scrolled to the end. False when the server sends none.
  final bool requireScrollToEnd;

  factory GateResult.fromJson(Map<String, dynamic> json) => GateResult(
    decision: Decision(json['decision'] as String),
    gate: json['gate'] as String,
    customer: json['customer'] as String,
    mode: GateMode(json['mode'] as String),
    language: json['language'] as String,
    pending: _docs(json['pending']),
    optionalPending: _docs(json['optional_pending']),
    documents: _docs(json['documents']),
    checkedAt: json['checked_at'] as String,
    theme: WorkspaceTheme.tryParse(json['theme']),
    requireScrollToEnd: json['require_scroll_to_end'] == true,
  );
}

/// The workspace's appearance as the server sends it with a gate check and a
/// document (`theme`): only the values set in the panel. The UI merges it per
/// value: what the app sets in code wins, then this, then the OpenConsentry
/// defaults.
final class WorkspaceTheme {
  const WorkspaceTheme({
    this.light = const WorkspaceColors(),
    this.dark = const WorkspaceColors(),
    this.cornerRadius,
    this.fontFamily,
  });

  final WorkspaceColors light;
  final WorkspaceColors dark;

  /// Corner radius of cards and buttons, 0 to 24.
  final double? cornerRadius;

  /// A font family name; the UI uses it only when the app has that font.
  final String? fontFamily;

  /// Reads `theme`. A malformed part is dropped rather than failing the
  /// answer: the look must never keep a gate from working.
  static WorkspaceTheme? tryParse(Object? json) {
    if (json is! Map) return null;
    final r = json['corner_radius'];
    final f = json['font_family'];
    return WorkspaceTheme(
      light: WorkspaceColors.fromJson(json['light']),
      dark: WorkspaceColors.fromJson(json['dark']),
      cornerRadius: r is num ? r.toDouble() : null,
      fontFamily: f is String ? f : null,
    );
  }

  @override
  bool operator ==(Object other) =>
      other is WorkspaceTheme &&
      other.light == light &&
      other.dark == dark &&
      other.cornerRadius == cornerRadius &&
      other.fontFamily == fontFamily;

  @override
  int get hashCode => Object.hash(light, dark, cornerRadius, fontFamily);
}

/// The colours of one mode as `#RRGGBB`; null where the panel left one unset.
final class WorkspaceColors {
  const WorkspaceColors({
    this.accent,
    this.accentForeground,
    this.background,
    this.surface,
    this.text,
    this.secondaryText,
    this.border,
    this.error,
  });

  final String? accent;
  final String? accentForeground;
  final String? background;
  final String? surface;
  final String? text;
  final String? secondaryText;
  final String? border;
  final String? error;

  /// Reads the server's snake_case keys (`accent_foreground`,
  /// `secondary_text`); a value that is not a string is dropped.
  factory WorkspaceColors.fromJson(Object? json) {
    if (json is! Map) return const WorkspaceColors();
    String? s(String key) {
      final v = json[key];
      return v is String ? v : null;
    }

    return WorkspaceColors(
      accent: s('accent'),
      accentForeground: s('accent_foreground'),
      background: s('background'),
      surface: s('surface'),
      text: s('text'),
      secondaryText: s('secondary_text'),
      border: s('border'),
      error: s('error'),
    );
  }

  @override
  bool operator ==(Object other) =>
      other is WorkspaceColors &&
      other.accent == accent &&
      other.accentForeground == accentForeground &&
      other.background == background &&
      other.surface == surface &&
      other.text == text &&
      other.secondaryText == secondaryText &&
      other.border == border &&
      other.error == error;

  @override
  int get hashCode => Object.hash(
    accent,
    accentForeground,
    background,
    surface,
    text,
    secondaryText,
    border,
    error,
  );
}

List<ConsentDocument> _docs(Object? v) => List.unmodifiable(
  (v as List<dynamic>).map(
    (e) => ConsentDocument.fromJson(e as Map<String, dynamic>),
  ),
);

/// One decision to record: the document and the exact version the person was
/// shown.
final class DecisionInput {
  const DecisionInput({
    required this.document,
    required this.versionId,
    required this.sha256,
    required this.action,
  });

  final String document;
  final String versionId;
  final String sha256;
  final DecisionAction action;

  Map<String, dynamic> toJson() => {
    'document': document,
    'version_id': versionId,
    'sha256': sha256,
    'action': action.value,
  };
}

/// How the decisions were asked for, sent with a recording. The consent gate
/// sends an explicit one with the documents opened and read to the end;
/// [ConsentClient.recordClickwrap] fills it in for a purchase button.
final class Presentation {
  const Presentation({
    required this.method,
    this.actionLabel,
    this.surface,
    this.openedDocuments = const [],
    this.scrolledDocuments,
    this.scrollRequired,
  });

  final PresentationMethod method;

  /// The button's text, for example `Buy`. At most 80 characters.
  final String? actionLabel;

  /// Where the button is, for example `paywall`. At most 40 characters of
  /// a-z, 0-9, `_` and `-`.
  final String? surface;

  /// Keys of the documents the person opened in the SDK's reader; each must
  /// be among the recorded decisions' documents.
  final List<String> openedDocuments;

  /// Keys of this recording's documents whose reader reached the end; a
  /// subset of [openedDocuments]. Null: not sent.
  final List<String>? scrolledDocuments;

  /// Whether this screen required reading to the end before a box unlocked.
  /// Null: not sent.
  final bool? scrollRequired;

  /// `opened_documents` is always sent, `[]` included.
  Map<String, dynamic> toJson() => {
    'method': method.value,
    'action_label': ?actionLabel,
    'surface': ?surface,
    'opened_documents': openedDocuments,
    'scrolled_documents': ?scrolledDocuments,
    'scroll_required': ?scrollRequired,
  };
}

/// One event of a [Receipt].
final class ReceiptEvent {
  const ReceiptEvent({
    required this.id,
    required this.seq,
    required this.document,
    required this.version,
    required this.action,
  });

  final String id;
  final int seq;
  final String document;
  final int version;
  final EventAction action;

  factory ReceiptEvent.fromJson(Map<String, dynamic> json) => ReceiptEvent(
    id: json['id'] as String,
    seq: (json['seq'] as num).toInt(),
    document: json['document'] as String,
    version: (json['version'] as num).toInt(),
    action: EventAction(json['action'] as String),
  );
}

/// The result of recording or withdrawing.
final class Receipt {
  const Receipt({required this.events, required this.replayed, this.gate});

  final List<ReceiptEvent> events;

  /// True when the same idempotency key was used before; this is the first
  /// receipt.
  final bool replayed;

  /// The gate after recording, present when a gate was given.
  final GateResult? gate;

  factory Receipt.fromJson(Map<String, dynamic> json) => Receipt(
    events: List.unmodifiable(
      (json['events'] as List<dynamic>).map(
        (e) => ReceiptEvent.fromJson(e as Map<String, dynamic>),
      ),
    ),
    replayed: json['replayed'] as bool,
    gate: json['gate'] == null
        ? null
        : GateResult.fromJson(json['gate'] as Map<String, dynamic>),
  );
}

/// True only for a successful check that answered allow.
///
/// Fail closed: treat any error, timeout or other answer as "not allowed".
bool isAllowed(GateResult? res) => res?.decision == Decision.allow;

bool _clickwrapCategory(ConsentDocument d) =>
    d.category == DocumentCategory.contract ||
    d.category == DocumentCategory.notice;

/// The gate's pending documents that a purchase button may accept: its
/// required, pending contracts and notices. Link these next to the button and
/// [ConsentClient.recordClickwrap] accepts them.
List<ConsentDocument> clickwrapDocuments(GateResult? res) => [
  for (final d in res?.pending ?? const <ConsentDocument>[])
    if (_clickwrapCategory(d)) d,
];

/// The gate's required, pending documents that need explicit consent and so
/// can never be accepted with a purchase button. Show them with `ConsentGate`
/// first.
List<ConsentDocument> explicitDocuments(GateResult? res) => [
  for (final d in res?.pending ?? const <ConsentDocument>[])
    if (!_clickwrapCategory(d)) d,
];
