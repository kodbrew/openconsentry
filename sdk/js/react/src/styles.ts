// The stylesheet of the gate and the reader. It is rendered once per page as a
// <style> element (React 19 hoists it into <head>, also when rendering on the
// server), so no bundler CSS loader is needed. Every rule is under
// `.oc-themed`, which `unstyled` leaves out, and has the specificity of one
// class, so an app's own `.oc-gate__…` rules win.

/** The colour variables, each set per mode by the theme (`--oc-l-…` and `--oc-d-…`). */
export const colorVars = [
  'accent',
  'accent-fg',
  'background',
  'surface',
  'text',
  'secondary',
  'border',
  'error',
  'accent-pressed',
  'accent-text',
  'accent-line',
  'accent-edge',
  'disabled',
  'subtle',
  'divider',
  'error-surface',
  'scrim',
] as const

const pick = (mode: 'l' | 'd') => colorVars.map((v) => `--oc-${v}:var(--oc-${mode}-${v});`).join('')
const T = ':where(.oc-themed)'

export const css = `
${T}{${pick('l')}color-scheme:light}
@media (prefers-color-scheme:dark){:where(.oc-themed:not([data-oc-scheme=light])){${pick('d')}color-scheme:dark}}
:where(.oc-themed[data-oc-scheme=dark]){${pick('d')}color-scheme:dark}
${T}{--oc-mono:ui-monospace,'SF Mono',SFMono-Regular,Menlo,Consolas,monospace;font-family:var(--oc-font);color:var(--oc-text);-webkit-font-smoothing:antialiased;text-align:start}
${T},${T} *,${T} *::before,${T} *::after{box-sizing:border-box}
${T} svg{flex:none}
${T} button{font:inherit;color:inherit;-webkit-tap-highlight-color:transparent}
${T} :focus-visible{outline:2px solid var(--oc-accent-line);outline-offset:2px}

${T}.oc-gate{background:var(--oc-background);width:100%;display:flex;flex-direction:column;min-height:100vh;min-height:100dvh}
${T} .oc-gate__form{display:flex;flex-direction:column;flex:1 0 auto}
${T} .oc-gate__main{flex:1 0 auto;padding:24px 20px 16px}
${T} .oc-gate__title{margin:0;font-size:1.5rem;line-height:1.875rem;font-weight:600;letter-spacing:-.01em}
${T} .oc-gate__intro{margin:6px 0 0;font-size:1rem;line-height:1.5rem;color:var(--oc-secondary)}
${T} .oc-gate__docs{margin-top:20px;display:flex;flex-direction:column;gap:12px}
${T} .oc-gate__doc{background:var(--oc-surface);border:1px solid var(--oc-divider);border-radius:var(--oc-radius);padding:16px 16px 8px}
${T} .oc-gate__doc-head{display:flex;gap:8px;align-items:flex-start;justify-content:space-between}
${T} .oc-gate__doc-title{margin:0;font-size:1.0625rem;line-height:1.5rem;font-weight:600;overflow-wrap:anywhere}
${T} .oc-gate__meta,${T} .oc-reader__meta{margin:2px 0 0;font:500 .75rem/1rem var(--oc-mono);letter-spacing:.06em;color:var(--oc-secondary)}
${T} .oc-gate__optional{flex:none;margin-top:2px;display:inline-flex;align-items:center;min-height:22px;padding:0 7px;border-radius:var(--oc-radius-sm);background:var(--oc-subtle);border:1px solid var(--oc-divider);color:var(--oc-secondary);font:500 .75rem/1rem var(--oc-mono);letter-spacing:.06em;white-space:nowrap}
${T} .oc-gate__read-row{display:flex;align-items:center;justify-content:space-between;gap:12px;margin-top:12px}
${T} .oc-gate__read{display:flex;align-items:center;gap:8px;width:100%;min-height:48px;padding:0 16px;margin:0;border:1px solid var(--oc-border);border-radius:var(--oc-radius);background:var(--oc-surface);color:var(--oc-text);font-weight:600;font-size:1rem;line-height:1.25rem;text-align:start;cursor:pointer}
${T} .oc-gate__read:active{background:var(--oc-subtle)}
${T} .oc-gate__read-label{flex:1}
${T} .oc-gate__chevron{color:var(--oc-secondary)}
${T} .oc-gate__read--again{width:auto;padding:0;margin:-2px 0 0;border-color:transparent;background:transparent;color:var(--oc-accent-text);font-size:.9375rem;gap:6px}
${T} .oc-gate__read--again:active{background:transparent}
${T} .oc-gate__read--again .oc-gate__read-label{text-decoration:underline;text-decoration-thickness:1px;text-underline-offset:3px}
${T} .oc-gate__readmark{display:inline-flex;align-items:center;gap:4px;color:var(--oc-secondary);font-size:.875rem;line-height:1.25rem}
${T} .oc-gate__sep{height:1px;background:var(--oc-divider);margin-top:8px}
${T} .oc-gate__agree{position:relative;display:flex;align-items:flex-start;gap:12px;min-height:48px;padding:12px 0 4px;cursor:pointer;font-size:1rem;line-height:1.5rem}
${T} .oc-gate__agree--locked{cursor:default;color:var(--oc-secondary)}
${T} .oc-gate__check{position:absolute;top:12px;left:0;width:24px;height:24px;margin:0;opacity:0;pointer-events:none}
${T} .oc-gate__box{width:24px;height:24px;border-radius:var(--oc-radius-sm);border:2px solid var(--oc-border);background:var(--oc-surface);display:grid;place-items:center;color:var(--oc-accent-fg)}
${T} .oc-gate__check:checked+.oc-gate__box{background:var(--oc-accent);border-color:var(--oc-accent-edge)}
${T} .oc-gate__check:disabled+.oc-gate__box{background:var(--oc-subtle);color:var(--oc-secondary)}
${T} .oc-gate__check:focus-visible+.oc-gate__box{outline:2px solid var(--oc-accent-line);outline-offset:3px}
${T} .oc-gate__hint{display:flex;gap:8px;align-items:flex-start;margin:0;padding:0 0 8px 36px;font-size:.875rem;line-height:1.25rem;color:var(--oc-secondary)}
${T} .oc-gate__hint svg{margin-top:2px}
${T} .oc-gate__footer{position:sticky;bottom:0;z-index:1;background:var(--oc-surface);border-top:1px solid var(--oc-divider);padding:12px 20px calc(12px + env(safe-area-inset-bottom,0px))}
${T} .oc-gate__progress{display:flex;align-items:center;gap:8px;margin:0 0 10px;font-size:.875rem;line-height:1.25rem;color:var(--oc-secondary)}
${T} .oc-gate__banner{display:flex;gap:10px;align-items:flex-start;margin:0 0 12px;padding:10px 12px;border:1px solid var(--oc-error);border-radius:var(--oc-radius);background:var(--oc-error-surface);color:var(--oc-error);font-size:.875rem;line-height:1.25rem}
${T} .oc-gate__banner svg{margin-top:1px}
${T} .oc-gate__submit{width:100%}
${T} .oc-gate__skeleton{display:flex;flex-direction:column;gap:10px;padding:16px;background:var(--oc-surface);border:1px solid var(--oc-divider);border-radius:var(--oc-radius)}
${T} .oc-skeleton{display:block;background:var(--oc-subtle);border-radius:8px}

${T} .oc-button{display:inline-flex;align-items:center;justify-content:center;gap:8px;min-height:48px;margin:0;padding:0 16px;border:1px solid transparent;border-radius:var(--oc-radius);font-weight:600;font-size:1rem;line-height:1.25rem;text-align:center;cursor:pointer}
${T} .oc-button--primary{background:var(--oc-accent);color:var(--oc-accent-fg);border-color:var(--oc-accent-edge)}
${T} .oc-button--primary:active{background:var(--oc-accent-pressed)}
${T} .oc-button--busy{cursor:progress}
${T} .oc-button[aria-disabled=true]:not([aria-busy=true]),${T} .oc-button:disabled{background:var(--oc-disabled);color:var(--oc-secondary);border-color:var(--oc-border);cursor:not-allowed}
${T} .oc-button--plain{background:transparent;color:var(--oc-text);min-width:48px;padding:0 12px}
${T} .oc-spinner{animation:oc-spin .8s linear infinite}
@media (prefers-reduced-motion:reduce){${T} .oc-spinner{animation-duration:2.4s}}
@keyframes oc-spin{to{transform:rotate(360deg)}}

${T} .oc-state{display:flex;flex-direction:column;align-items:center;justify-content:center;text-align:center;padding:48px 32px;flex:1}
${T} .oc-state__icon{width:56px;height:56px;border-radius:50%;display:grid;place-items:center;margin-bottom:16px;background:var(--oc-subtle);color:var(--oc-text);border:1px solid var(--oc-divider)}
${T} .oc-state__icon--error{background:var(--oc-error-surface);color:var(--oc-error);border-color:var(--oc-error)}
${T} .oc-state__title{margin:0;font-size:1.1875rem;line-height:1.625rem;font-weight:600}
${T} .oc-state__text{margin:6px 0 0;font-size:1rem;line-height:1.5rem;color:var(--oc-secondary);max-width:320px}
${T} .oc-state .oc-button{margin-top:20px;min-width:180px}

${T}.oc-reader{position:fixed;inset:0;margin:0;padding:0;border:0;width:100vw;height:100vh;height:100dvh;max-width:none;max-height:none;background:var(--oc-surface);color:var(--oc-text);overflow:hidden}
${T}.oc-reader[open]{display:flex;flex-direction:column}
${T}.oc-reader::backdrop{background:rgba(14,18,34,.4);background:var(--oc-scrim)}
${T} .oc-reader__head{flex:none;position:relative;display:flex;align-items:center;gap:12px;padding:8px 8px 8px 20px;border-bottom:1px solid var(--oc-divider);background:var(--oc-surface)}
${T} .oc-reader__heading{flex:1;min-width:0;padding:4px 0}
${T} .oc-reader__title{margin:0;font-size:1.0625rem;line-height:1.375rem;font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
${T} .oc-reader__meta{margin-top:3px}
${T} .oc-reader__progress{position:absolute;left:0;bottom:-1px;height:3px;background:var(--oc-accent-line)}
${T} .oc-reader__body{flex:1;min-height:0;overflow-y:auto;overscroll-behavior:contain;padding:20px 20px 32px;outline-offset:-2px}
${T} .oc-reader__text{font-size:1rem;line-height:1.625rem;max-width:68ch;overflow-wrap:break-word}
${T} .oc-reader__text h1,${T} .oc-reader__text h2,${T} .oc-reader__text h3{font-size:1.1875rem;line-height:1.625rem;font-weight:600;margin:24px 0 6px}
${T} .oc-reader__text>:first-child{margin-top:0}
${T} .oc-reader__text p{margin:0 0 12px}
${T} .oc-reader__text ul,${T} .oc-reader__text ol{margin:0 0 12px;padding-left:22px}
${T} .oc-reader__text li{margin-bottom:4px}
${T} .oc-reader__text a{color:var(--oc-accent-text);text-decoration:underline;text-underline-offset:2px}
${T} .oc-reader__text table{border-collapse:collapse;width:100%;font-size:.9375rem;line-height:1.375rem;margin:4px 0 12px}
${T} .oc-reader__text th,${T} .oc-reader__text td{border:1px solid var(--oc-divider);padding:6px 10px;text-align:start;vertical-align:top}
${T} .oc-reader__text th{background:var(--oc-subtle);font-weight:600}
${T} .oc-reader__end{height:1px}
${T} .oc-sr-only{position:absolute;width:1px;height:1px;margin:-1px;padding:0;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border:0}
${T} .oc-reader__loading{display:flex;flex-direction:column;gap:12px;max-width:68ch}
${T} .oc-reader__footer{flex:none;border-top:1px solid var(--oc-divider);padding:12px 20px calc(12px + env(safe-area-inset-bottom,0px));background:var(--oc-surface)}
${T} .oc-reader__footer .oc-button{width:100%}

@media (min-width:600px){
${T}.oc-gate{max-width:560px;margin-inline:auto;border:1px solid var(--oc-divider);border-radius:var(--oc-radius-lg);overflow:clip;min-height:0;max-height:90vh;max-height:90dvh}
${T} .oc-gate__form{display:flex;flex-direction:column;flex:1 1 auto;min-height:0}
${T} .oc-gate__main{display:flex;flex-direction:column;flex:1 1 auto;min-height:0;padding:28px 28px 0}
${T} .oc-gate__docs{flex:1 1 auto;min-height:0;overflow-y:auto;overscroll-behavior:contain;margin-inline:-6px;padding:0 6px 20px}
${T} .oc-gate__main>.oc-gate__title,${T} .oc-gate__main>.oc-gate__intro{flex:none}
${T} .oc-gate__footer{flex:none;position:static;display:flex;align-items:center;justify-content:space-between;gap:16px;padding:16px 28px}
${T} .oc-gate__progress{margin:0}
${T} .oc-gate__banner{margin:0;flex:1}
${T} .oc-gate__submit{width:auto;min-width:180px;margin-inline-start:auto}
${T}.oc-reader{inset:0;margin:auto;width:min(760px,calc(100vw - 48px));height:min(720px,calc(100vh - 48px));height:min(720px,calc(100dvh - 48px));border:1px solid var(--oc-divider);border-radius:var(--oc-radius-lg);box-shadow:0 24px 60px -20px rgba(14,18,34,.45)}
${T} .oc-reader__body{padding:28px 40px}
${T} .oc-reader__footer{display:flex;justify-content:flex-end;padding:16px 28px}
${T} .oc-reader__footer .oc-button{width:auto;min-width:220px}
}
`
