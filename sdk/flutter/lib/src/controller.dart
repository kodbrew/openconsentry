import 'dart:convert';

import 'package:flutter/foundation.dart';

import 'client.dart';
import 'models.dart';

/// Where the gate is.
sealed class GateState {
  const GateState();
}

final class GateLoading extends GateState {
  const GateLoading();
}

final class GateAllowed extends GateState {
  const GateAllowed();
}

final class GateFailed extends GateState {
  const GateFailed();
}

final class GateConsent extends GateState {
  const GateConsent(this.result);
  final GateResult result;
}

/// The state machine behind `ConsentGate`: loading, allowed, error, or the
/// consent form with its opened, read-to-the-end and ticked documents.
class ConsentGateController extends ChangeNotifier {
  ConsentGateController({
    required this.client,
    required this.gate,
    this.language,
    this.offerOptional = false,
    this.requireScrollToEnd,
    this.metadata,
    this.onAllow,
    this.onError,
  });

  ConsentClient client;
  String gate;
  String? language;
  bool offerOptional;

  /// The screen's choice; null follows the gate's `require_scroll_to_end`.
  bool? requireScrollToEnd;
  Map<String, Object?>? metadata;
  void Function(GateResult res, Receipt? receipt)? onAllow;
  void Function(Object error)? onError;

  GateState _state = const GateLoading();
  final Set<String> _opened = {};
  final Set<String> _scrolled = {};
  final Set<String> _agreed = {};
  ConsentDocument? _open;
  double _readerProgress = 0;
  bool _readerAtEnd = false;
  bool _busy = false;
  bool _saveError = false;
  WorkspaceTheme? _serverTheme;
  int _generation = 0;
  bool _disposed = false;

  /// The idempotency key of a recording that failed without a refusal, with
  /// the request it was sent with. Continue sends the same key while the
  /// whole request (decisions, presentation, metadata, language and gate)
  /// stays the same, so a recording the server did make is not made twice.
  /// A changed request takes a new key, as the server refuses one key with
  /// two bodies. When the failure left it unsure whether the save landed
  /// ([unsure]) and only the presentation or metadata changed, Continue first
  /// checks the gate: if none of the asked versions is pending any more, that
  /// save was the recording. Changed decisions are a new choice and are
  /// always sent. A new check starts with a new key.
  ({String body, String decisions, String key, bool unsure})? _retryKey;

  GateState get state => _state;

  /// Version ids whose text was on screen in the reader.
  Set<String> get opened => Set.unmodifiable(_opened);

  /// Version ids whose reader reached the end of the text.
  Set<String> get scrolled => Set.unmodifiable(_scrolled);

  /// Version ids whose box is ticked.
  Set<String> get agreed => Set.unmodifiable(_agreed);

  /// The document open in the reader.
  ConsentDocument? get openDocument => _open;

  /// How far this open of the reader got, 0 to 1. Every open starts at 0.
  double get readerProgress => _readerProgress;

  /// This open of the reader reached the end of the text. Every open starts
  /// without it, even for a document read to the end before: Accept in the
  /// reader is evidence of reading in that open.
  bool get readerAtEnd => _readerAtEnd;

  /// Whether Accept in the open reader works: the text was opened, and read
  /// to the end in this open when that is required.
  bool get canAcceptInReader {
    final doc = _open;
    if (doc == null || !_opened.contains(doc.versionId)) return false;
    return !scrollRequired || _readerAtEnd;
  }

  bool get busy => _busy;

  /// The last recording failed; the form stays and Continue retries.
  bool get saveError => _saveError;

  /// The workspace's appearance from the last answer, kept while a new check
  /// loads.
  WorkspaceTheme? get serverTheme => _serverTheme;

  /// Asks the server and moves to allowed, consent or error. A newer check
  /// drops the answer of an older one.
  Future<void> check() async {
    final mine = ++_generation;
    _retryKey = null;
    _setState(const GateLoading());
    try {
      final res = await client.checkGate(gate, language: language);
      if (mine != _generation || _disposed) return;
      _settle(res);
    } catch (e) {
      if (mine != _generation || _disposed) return;
      _setState(const GateFailed());
      onError?.call(e);
    }
  }

  /// Required documents first, then optional ones.
  List<ConsentDocument> get documents => switch (_state) {
    GateConsent(:final result) => [
      ...result.pending,
      ...result.optionalPending,
    ],
    _ => const [],
  };

  /// True once every required box is ticked.
  bool get ready => switch (_state) {
    GateConsent(:final result) => result.pending.every(
      (d) => _agreed.contains(d.versionId),
    ),
    _ => false,
  };

  /// Required documents and how many of them are ticked.
  ({int accepted, int required}) get requiredProgress => switch (_state) {
    GateConsent(:final result) => (
      accepted: result.pending
          .where((d) => _agreed.contains(d.versionId))
          .length,
      required: result.pending.length,
    ),
    _ => (accepted: 0, required: 0),
  };

  /// Whether a box unlocks only once its text was read to the end: the
  /// screen's [requireScrollToEnd], else the gate's setting.
  bool get scrollRequired =>
      requireScrollToEnd ??
      switch (_state) {
        GateConsent(:final result) => result.requireScrollToEnd,
        _ => false,
      };

  /// A box can be ticked once its text was opened, or read to the end when
  /// that is required.
  bool isUnlocked(ConsentDocument doc) => scrollRequired
      ? _scrolled.contains(doc.versionId)
      : _opened.contains(doc.versionId);

  /// Opens the reader on [doc], at the top, with no progress and Accept
  /// locked when reading to the end is required.
  void open(ConsentDocument doc) {
    _resetReader();
    _open = doc;
    _notify();
  }

  void close() {
    if (_open == null) return;
    _open = null;
    _resetReader();
    _notify();
  }

  void _resetReader() {
    _readerProgress = 0;
    _readerAtEnd = false;
  }

  /// The reader's progress through the text of [doc].
  void readerProgressed(ConsentDocument doc, double progress) {
    if (_open?.versionId != doc.versionId) return;
    final p = progress.clamp(0, 1).toDouble();
    if (p == _readerProgress) return;
    _readerProgress = p;
    _notify();
  }

  /// The reader shows the text of [doc].
  void didOpen(ConsentDocument doc) {
    if (_opened.add(doc.versionId)) _notify();
  }

  /// The reader reached the end of the text (or a screen reader its last
  /// element).
  void reachedEnd(ConsentDocument doc) {
    final a = _opened.add(doc.versionId);
    final b = _scrolled.add(doc.versionId);
    var c = false;
    if (_open?.versionId == doc.versionId && !_readerAtEnd) {
      _readerAtEnd = true;
      _readerProgress = 1;
      c = true;
    }
    if (a || b || c) _notify();
  }

  /// Accept in the reader: ticks the box and closes the reader. Ignored until
  /// the end was reached in this open, when that is required.
  void acceptInReader(ConsentDocument doc) {
    if (_open?.versionId != doc.versionId || !canAcceptInReader) return;
    _agreed.add(doc.versionId);
    _open = null;
    _notify();
  }

  /// Ticks or unticks a box. A box can change only once it is unlocked.
  void toggle(ConsentDocument doc) {
    if (!isUnlocked(doc)) return;
    if (!_agreed.remove(doc.versionId)) _agreed.add(doc.versionId);
    _notify();
  }

  /// What this screen showed, sent with the decisions: the documents opened
  /// and read to the end, and whether reading to the end was required.
  Presentation get presentation {
    final docs = documents;
    List<String> keys(bool Function(ConsentDocument) test) =>
        docs.where(test).map((d) => d.document).toSet().toList();
    return Presentation(
      method: PresentationMethod.explicit,
      openedDocuments: keys((d) => _opened.contains(d.versionId)),
      scrolledDocuments: keys(
        (d) => _scrolled.contains(d.versionId) && _opened.contains(d.versionId),
      ),
      scrollRequired: scrollRequired,
    );
  }

  /// Records every shown document: ticked ones as accepted, unticked
  /// (optional) ones as declined. When it fails, the form stays with a save
  /// error and Continue tries again with the same idempotency key.
  Future<void> submit() async {
    final state = _state;
    if (!ready || _busy || state is! GateConsent) return;
    final decisions = [
      for (final d in documents)
        DecisionInput(
          document: d.document,
          versionId: d.versionId,
          sha256: d.sha256,
          action: _agreed.contains(d.versionId)
              ? DecisionAction.accept
              : DecisionAction.decline,
        ),
    ];
    final gate = this.gate;
    final language = state.result.language;
    final metadata = this.metadata;
    final presentation = this.presentation;
    final chosen = jsonEncode([for (final d in decisions) d.toJson()]);
    // The gate or client may change while the answer is on its way; an
    // answer for the old one must not open the new one.
    final mine = _generation;
    final client = this.client;
    bool stale() =>
        _disposed ||
        mine != _generation ||
        !identical(client, this.client) ||
        gate != this.gate;
    _busy = true;
    _saveError = false;
    _notify();
    String? body;
    try {
      // Inside the try: metadata JSON cannot hold (a DateTime, say) fails
      // here, and the form must still leave busy and report it.
      body = encodeBody({
        'gate': gate,
        'language': language,
        'decisions': chosen,
        'metadata': metadata,
        'presentation': presentation.toJson(),
      });
      final retry = _retryKey;
      if (retry == null || retry.body != body) {
        if (retry != null && retry.unsure && retry.decisions == chosen) {
          // The last save may have landed and the decisions are the same (only
          // the presentation or metadata changed): a new key would record them
          // again, so ask first.
          final now = await client.checkGate(gate, language: this.language);
          if (stale()) return;
          final asked = {for (final d in decisions) d.versionId};
          final open = [
            ...now.pending,
            ...now.optionalPending,
          ].any((d) => asked.contains(d.versionId));
          if (!open) {
            // It landed: that save is the recording. Show what the gate asks
            // for now.
            _retryKey = null;
            _settle(now);
            return;
          }
        }
        _retryKey = (
          body: body,
          decisions: chosen,
          key: newIdempotencyKey(),
          unsure: false,
        );
      }
      final idempotencyKey = _retryKey!.key;
      final receipt = await client.record(
        gate: gate,
        language: language,
        decisions: decisions,
        idempotencyKey: idempotencyKey,
        metadata: metadata,
        presentation: presentation,
      );
      if (stale()) return;
      _retryKey = null;
      final g = receipt.gate;
      if (g != null &&
          (g.gate != gate || g.customer != state.result.customer)) {
        await check(); // the receipt is for another gate or customer: ask again
      } else if (g != null && isAllowed(g)) {
        _setState(const GateAllowed());
        onAllow?.call(g, receipt);
      } else if (g != null && g.decision == Decision.consentRequired) {
        _setState(GateConsent(g)); // a newer version appeared meanwhile
      } else {
        await check();
      }
    } catch (e) {
      if (stale()) return;
      final retry = _retryKey;
      if (retry != null && retry.body == body && _unsure(e)) {
        _retryKey = (
          body: retry.body,
          decisions: retry.decisions,
          key: retry.key,
          unsure: true,
        );
      }
      onError?.call(e);
      // The server refused these decisions (a version changed, say): show the
      // gate as it is now.
      if (e is ConsentError &&
          e.status >= 400 &&
          e.status < 500 &&
          e.status != 408 &&
          e.status != 429) {
        _retryKey = null;
        await check();
      }
      if (_state is GateConsent) _saveError = true;
    } finally {
      _busy = false;
      _notify();
    }
  }

  /// Shows a gate answer: allowed, the form, or an error.
  void _settle(GateResult res) {
    _serverTheme = res.theme;
    if (isAllowed(res) && !(offerOptional && res.optionalPending.isNotEmpty)) {
      _setState(const GateAllowed());
      onAllow?.call(res, null);
    } else if (res.decision == Decision.allow ||
        res.decision == Decision.consentRequired) {
      _setState(GateConsent(res));
    } else {
      _setState(const GateFailed());
    }
  }

  /// The empty form's Continue: an allowed gate opens, anything else is
  /// asked again.
  Future<void> finishEmpty() async {
    final state = _state;
    if (state is GateConsent && isAllowed(state.result)) {
      _setState(const GateAllowed());
      onAllow?.call(state.result, null);
    } else {
      await check();
    }
  }

  /// The form's opened, read and ticked boxes live only while the form is
  /// shown.
  void _setState(GateState next) {
    if (next is! GateConsent) {
      _opened.clear();
      _scrolled.clear();
      _agreed.clear();
      _open = null;
      _resetReader();
    }
    _saveError = false;
    _state = next;
    _notify();
  }

  void _notify() {
    if (!_disposed) notifyListeners();
  }

  @override
  void dispose() {
    _disposed = true;
    _generation++;
    super.dispose();
  }
}

/// Whether the server may have stored a recording that failed this way: the
/// request went out and no clear answer came (no answer, a timeout, a broken
/// body), or a server error. A client-side failure (a token, a body that could
/// not be encoded) sent nothing.
bool _unsure(Object e) =>
    e is ConsentError &&
    (e.status == 0
        ? const {'network', 'timeout', 'bad_response'}.contains(e.code)
        : e.status == 408 || e.status >= 500);
