export {
  createBrowserClient as createClient,
  isAllowed,
  clickwrapDocuments,
  explicitDocuments,
  attachDocumentReader,
  ConsentError,
  ConsentRequiresExplicitError,
  DocumentCategory,
} from '@openconsentry/react/client'
export type {
  BrowserClient,
  BrowserClientOptions,
  ClickwrapOptions,
  ClientDocument,
  ConsentDocument,
  DecisionInput,
  DocumentOptions,
  DocumentReaderHost,
  DocumentVersion,
  GateResult,
  Presentation,
  Receipt,
  RecordInput,
} from '@openconsentry/react/client'
export { ConsentGate, DocumentReader, labelsEn, labelsTr } from './ConsentGate.js'
export type { ConsentGateProps, ConsentLabels, DocumentReaderProps } from './ConsentGate.js'
