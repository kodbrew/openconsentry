export {
  createBrowserClient as createClient,
  isAllowed,
  accepting,
  declining,
  clickwrapDocuments,
  explicitDocuments,
  attachDocumentReader,
  ConsentError,
  ConsentRequiresExplicitError,
  DocumentCategory,
} from '@openconsentry/react/client'
export type {
  BrowserClient,
  BrowserClient as Client,
  BrowserClientOptions,
  BrowserClientOptions as ClientOptions,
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
export { ConsentThemeProvider, resetThemeWarnings, useResolvedTheme } from './theme.js'
export type { ColorScheme, ConsentThemeProviderProps, ThemeProps } from './theme.js'
export {
  autoForeground,
  contrastRatio,
  contrastWarning,
  defaultTheme,
  fromServerTheme,
  isHexColor,
  mergeThemes,
  mixColors,
  resolveTheme,
  tokenNames,
  validateTheme,
  wireName,
} from '@openconsentry/react/theme'
export type { ColorMode, ConsentTheme, ContrastCheck, DerivedColors, ResolvedTheme, ServerTheme, ServerThemeColors, ThemeColors } from '@openconsentry/react/theme'
