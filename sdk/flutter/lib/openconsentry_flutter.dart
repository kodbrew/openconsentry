/// OpenConsentry for Flutter: a client for client tokens, a `ConsentGate`
/// widget that shows your screen only after the server answers allow, a
/// reader for single documents (`openDocument`), and `OpenConsentryTheme`
/// for their look.
library;

export 'src/client.dart'
    show ConsentClient, ConsentError, ConsentRequiresExplicitException;
export 'src/consent_gate.dart' show ConsentGate;
export 'src/document_reader.dart' show openDocument;
export 'src/labels.dart' show ConsentLabels;
export 'src/theme.dart'
    show ContrastCheck, OpenConsentryColors, OpenConsentryTheme;
export 'src/models.dart'
    show
        ConsentDocument,
        Decision,
        DecisionAction,
        DecisionInput,
        DocumentCategory,
        DocumentVersion,
        GateResult,
        Presentation,
        PresentationMethod,
        Receipt,
        ReceiptEvent,
        WorkspaceColors,
        WorkspaceTheme,
        clickwrapDocuments,
        explicitDocuments,
        isAllowed;
