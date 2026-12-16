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
/// consent form with its read and ticked boxes.
class ConsentGateController extends ChangeNotifier {
  ConsentGateController({
    required this.client,
    required this.gate,
    this.language,
    this.offerOptional = false,
    this.metadata,
    this.onAllow,
    this.onError,
  });

  ConsentClient client;
  String gate;
  String? language;
  bool offerOptional;
  Map<String, Object?>? metadata;
  void Function(GateResult res, Receipt? receipt)? onAllow;
  void Function(Object error)? onError;

  GateState _state = const GateLoading();
  final Set<String> _read = {};
  final Set<String> _agreed = {};
  ConsentDocument? _open;
  bool _busy = false;
  int _generation = 0;
  bool _disposed = false;

  GateState get state => _state;

  /// Version ids whose text was read to the end.
  Set<String> get read => Set.unmodifiable(_read);

  /// Version ids whose box is ticked.
  Set<String> get agreed => Set.unmodifiable(_agreed);

  /// The document open in the reader.
  ConsentDocument? get openDocument => _open;

  bool get busy => _busy;

  /// Asks the server and moves to allowed, consent or error. A newer check
  /// drops the answer of an older one.
  Future<void> check() async {
    final mine = ++_generation;
    _setState(const GateLoading());
    try {
      final res = await client.checkGate(gate, language: language);
      if (mine != _generation || _disposed) return;
      if (isAllowed(res) && offerOptional && res.optionalPending.isNotEmpty) {
        _setState(GateConsent(res));
      } else if (isAllowed(res)) {
        _setState(const GateAllowed());
        onAllow?.call(res, null);
      } else if (res.decision == Decision.consentRequired) {
        _setState(GateConsent(res));
      } else {
        _setState(const GateFailed());
      }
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

  void open(ConsentDocument doc) {
    _open = doc;
    _notify();
  }

  void close() {
    if (_open == null) return;
    _open = null;
    _notify();
  }

  /// The reader reached the end of the text: the box unlocks.
  void markRead(ConsentDocument doc) {
    if (_read.add(doc.versionId)) _notify();
  }

  /// Accept in the reader: ticks the box and closes the reader.
  void acceptInReader(ConsentDocument doc) {
    _read.add(doc.versionId);
    _agreed.add(doc.versionId);
    _open = null;
    _notify();
  }

  /// Ticks or unticks a box. A box can change only after its text was read.
  void toggle(ConsentDocument doc) {
    if (!_read.contains(doc.versionId)) return;
    if (!_agreed.remove(doc.versionId)) _agreed.add(doc.versionId);
    _notify();
  }

  /// Records every shown document: ticked ones as accepted, unticked
  /// (optional) ones as declined.
  Future<void> submit() async {
    final state = _state;
    if (!ready || _busy || state is! GateConsent) return;
    _busy = true;
    _notify();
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
    // The gate or client may change while the answer is on its way; an
    // answer for the old one must not open the new one.
    final mine = _generation;
    final client = this.client;
    final gate = this.gate;
    bool stale() =>
        _disposed ||
        mine != _generation ||
        !identical(client, this.client) ||
        gate != this.gate;
    try {
      final receipt = await client.record(
        gate: gate,
        language: state.result.language,
        decisions: decisions,
        metadata: metadata,
      );
      if (stale()) return;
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
      onError?.call(e);
      await check();
    } finally {
      _busy = false;
      _notify();
    }
  }

  /// The form's read and ticked boxes live only while the form is shown.
  void _setState(GateState next) {
    if (next is! GateConsent) {
      _read.clear();
      _agreed.clear();
      _open = null;
    }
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
