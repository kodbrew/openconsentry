export {
  createBrowserClient,
  isAllowed,
  accepting,
  declining,
  clickwrapDocuments,
  explicitDocuments,
  attachDocumentReader,
  ConsentError,
  ConsentRequiresExplicitError,
  DocumentCategory,
} from './client.js'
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
} from './client.js'
export { ConsentGate, labelsEn, labelsTr } from './ConsentGate.js'
export type { ConsentGateProps, ConsentLabels } from './ConsentGate.js'
export { DocumentReader } from './DocumentReader.js'
export type { DocumentReaderProps } from './DocumentReader.js'
// The theme's maths (resolveTheme, validateTheme, …) is in '@openconsentry/react/theme'.
export type { ConsentTheme, ServerTheme, ServerThemeColors, ThemeColors } from './theme.js'
export type { ColorScheme, ThemeProps } from './ui.js'
