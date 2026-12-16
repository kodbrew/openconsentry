/// The answer of a gate: [Decision.allow] or [Decision.consentRequired].
///
/// A value the SDK does not know still decodes, and is never `allow`.
final class Decision {
  const Decision(this.value);

  /// The raw value, for example `allow`.
  final String value;

  static const allow = Decision('allow');
  static const consentRequired = Decision('consent_required');

  @override
  bool operator ==(Object other) => other is Decision && other.value == value;

  @override
  int get hashCode => value.hashCode;

  @override
  String toString() => value;
}

/// A document version as shown to the person.
final class ConsentDocument {
  const ConsentDocument({
    required this.document,
    required this.documentId,
    required this.name,
    required this.kind,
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
  });

  final String document;
  final String documentId;
  final String name;
  final String kind;
  final bool required;

  /// One of `missing`, `outdated`, `accepted`, `declined` or `withdrawn`.
  final String status;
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

  factory ConsentDocument.fromJson(Map<String, dynamic> json) =>
      ConsentDocument(
        document: json['document'] as String,
        documentId: json['document_id'] as String,
        name: json['name'] as String,
        kind: json['kind'] as String,
        required: json['required'] as bool,
        status: json['status'] as String,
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
  });

  final Decision decision;
  final String gate;
  final String customer;

  /// `live` or `test`.
  final String mode;
  final String language;
  final List<ConsentDocument> pending;
  final List<ConsentDocument> optionalPending;
  final List<ConsentDocument> documents;

  /// RFC 3339.
  final String checkedAt;

  factory GateResult.fromJson(Map<String, dynamic> json) => GateResult(
    decision: Decision(json['decision'] as String),
    gate: json['gate'] as String,
    customer: json['customer'] as String,
    mode: json['mode'] as String,
    language: json['language'] as String,
    pending: _docs(json['pending']),
    optionalPending: _docs(json['optional_pending']),
    documents: _docs(json['documents']),
    checkedAt: json['checked_at'] as String,
  );
}

List<ConsentDocument> _docs(Object? v) => List.unmodifiable(
  (v as List<dynamic>).map(
    (e) => ConsentDocument.fromJson(e as Map<String, dynamic>),
  ),
);

/// What to record for a document.
enum DecisionAction { accept, decline }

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
    'action': action.name,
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
  final String action;

  factory ReceiptEvent.fromJson(Map<String, dynamic> json) => ReceiptEvent(
    id: json['id'] as String,
    seq: (json['seq'] as num).toInt(),
    document: json['document'] as String,
    version: (json['version'] as num).toInt(),
    action: json['action'] as String,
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
