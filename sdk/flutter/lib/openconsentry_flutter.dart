/// OpenConsentry for Flutter: a client for client tokens and a `ConsentGate`
/// widget that shows your screen only after the server answers allow.
library;

export 'src/client.dart' show ConsentClient, ConsentError;
export 'src/consent_gate.dart' show ConsentGate;
export 'src/labels.dart' show ConsentLabels;
export 'src/models.dart'
    show
        ConsentDocument,
        Decision,
        DecisionAction,
        DecisionInput,
        GateResult,
        Receipt,
        ReceiptEvent,
        isAllowed;
