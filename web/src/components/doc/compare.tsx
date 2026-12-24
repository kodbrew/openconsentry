import { useMemo, useState, type ReactNode } from 'react'
import { diffArrays, diffWords, type Change } from 'diff'
import { ArrowRight } from 'lucide-react'
import type { Content, Version } from '@/lib/types'
import { useI18n } from '@/i18n'
import { cn } from '@/lib/utils'
import { Select } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/misc'
import { countWords } from '@/components/editor'
import { useVersion } from './use-draft'
import { LanguageTabs } from './language-tabs'

type Tag = 'title' | 'h1' | 'h2' | 'h3' | 'h4' | 'p' | 'li' | 'tr'
interface Block {
  tag: Tag
  text: string
}

/** The text of a version as a list of blocks (title, headings, paragraphs, list items, table rows). */
function blocksOf(c: Content | null): Block[] {
  if (!c) return []
  const out: Block[] = []
  if (c.title.trim()) out.push({ tag: 'title', text: c.title.trim() })
  const doc = new DOMParser().parseFromString(c.body_html, 'text/html')
  doc.body.querySelectorAll('h1, h2, h3, h4, p, li, tr').forEach((el) => {
    const tag = el.tagName.toLowerCase() as Tag
    // A paragraph inside a list item or table cell belongs to that item.
    if (tag === 'p' && el.closest('li, tr')) return
    const text =
      tag === 'tr'
        ? [...el.children].map((cell) => (cell.textContent ?? '').trim()).join('  |  ')
        : tag === 'li'
          ? [...el.childNodes]
              .filter((n) => !(n instanceof Element && /^(UL|OL)$/.test(n.tagName)))
              .map((n) => n.textContent ?? '')
              .join(' ')
          : (el.textContent ?? '')
    const clean = text.replace(/\s+/g, ' ').trim()
    if (clean) out.push({ tag, text: clean })
  })
  return out
}

type Row =
  | { kind: 'same'; block: Block }
  | { kind: 'added' | 'removed'; block: Block }
  | { kind: 'changed'; tag: Tag; parts: Change[] }

/**
 * Lines up the blocks of two versions, then marks word changes inside blocks
 * that were edited, so headings and paragraphs keep their shape in the comparison.
 */
function compareBlocks(a: Block[], b: Block[]): Row[] {
  const key = (x: Block) => `${x.tag}␟${x.text}`
  const ops = diffArrays(a.map(key), b.map(key))
  const parse = (k: string): Block => {
    const [tag, text] = k.split('␟')
    return { tag: tag as Tag, text }
  }
  const rows: Row[] = []
  for (let i = 0; i < ops.length; i++) {
    const op = ops[i]
    if (!op.added && !op.removed) {
      op.value.forEach((k) => rows.push({ kind: 'same', block: parse(k) }))
      continue
    }
    const next = ops[i + 1]
    if (op.removed && next?.added) {
      // Pair removed and added blocks: the same position was most likely edited.
      const del = op.value.map(parse)
      const add = next.value.map(parse)
      const n = Math.min(del.length, add.length)
      for (let j = 0; j < n; j++) rows.push({ kind: 'changed', tag: add[j].tag, parts: diffWords(del[j].text, add[j].text) })
      del.slice(n).forEach((block) => rows.push({ kind: 'removed', block }))
      add.slice(n).forEach((block) => rows.push({ kind: 'added', block }))
      i++
      continue
    }
    op.value.forEach((k) => rows.push({ kind: op.added ? 'added' : 'removed', block: parse(k) }))
  }
  return rows
}

function BlockEl({ tag, children, className }: { tag: Tag; children: ReactNode; className?: string }) {
  switch (tag) {
    case 'title':
      return <h1 className={cn('font-serif text-[26px] leading-tight font-semibold', className)}>{children}</h1>
    case 'h1':
      return <h1 className={className}>{children}</h1>
    case 'h2':
      return <h2 className={className}>{children}</h2>
    case 'h3':
      return <h3 className={className}>{children}</h3>
    case 'h4':
      return <h4 className={className}>{children}</h4>
    case 'li':
      return <p className={cn('relative pl-5 before:absolute before:left-1 before:content-["•"]', className)}>{children}</p>
    case 'tr':
      return <p className={cn('font-mono text-[0.85em]', className)}>{children}</p>
    default:
      return <p className={className}>{children}</p>
  }
}

/**
 * Differences between two versions in one language. The draft is compared as
 * it is in the editor, including changes not saved yet.
 */
export function Compare({
  docId,
  versions,
  langs,
  initialFrom,
  initialTo,
  liveDraft,
}: {
  docId: string
  versions: Version[]
  langs: string[]
  initialFrom: number
  initialTo: number
  liveDraft?: { number: number; contents: Record<string, Content> }
}) {
  const { t, number } = useI18n()
  const sorted = [...versions].sort((a, b) => b.number - a.number)
  const [fromN, setFromN] = useState(initialFrom)
  const [toN, setToN] = useState(initialTo)
  const [lang, setLang] = useState(langs[0])
  const [onlyChanges, setOnlyChanges] = useState(false)
  const a = useVersion(docId, liveDraft?.number === fromN ? undefined : fromN)
  const b = useVersion(docId, liveDraft?.number === toN ? undefined : toN)
  const pick = (n: number, data: { contents: Content[] } | undefined): Content | null | undefined => {
    if (liveDraft?.number === n) return liveDraft.contents[lang] ?? null
    if (!data) return undefined
    return data.contents.find((c) => c.language === lang) ?? null
  }
  const ca = pick(fromN, a.data)
  const cb = pick(toN, b.data)
  const rows = useMemo(() => (ca === undefined || cb === undefined ? null : compareBlocks(blocksOf(ca), blocksOf(cb))), [ca, cb])

  let added = 0
  let removed = 0
  for (const r of rows ?? []) {
    if (r.kind === 'added') added += countWords(r.block.text)
    else if (r.kind === 'removed') removed += countWords(r.block.text)
    else if (r.kind === 'changed')
      for (const p of r.parts) {
        if (p.added) added += countWords(p.value)
        else if (p.removed) removed += countWords(p.value)
      }
  }

  const options = sorted.map((v) => ({
    value: String(v.number),
    label: `v${v.number}${v.status === 'draft' ? ` · ${t('version.draft')}` : ''}`,
    hint: v.change_summary || undefined,
  }))

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <Select aria-label={t('doc.from')} className="w-36" value={String(fromN)} onChange={(v) => setFromN(Number(v))} options={options} />
        <ArrowRight className="size-4 text-muted" />
        <Select aria-label={t('doc.to')} className="w-36" value={String(toN)} onChange={(v) => setToN(Number(v))} options={options} />
        <span className="flex-1" />
        <LanguageTabs langs={langs} value={lang} onChange={setLang} />
      </div>

      <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-[12.5px] text-muted">
        {rows &&
          (added + removed === 0 ? (
            <span>{t('doc.identical')}</span>
          ) : (
            <>
              <span className="inline-flex items-center gap-1.5">
                <span className="inline-block size-2.5 rounded-sm bg-seal/70" />
                {t('doc.wordsAdded', { n: number(added) })}
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="inline-block size-2.5 rounded-sm bg-rose/70" />
                {t('doc.wordsRemoved', { n: number(removed) })}
              </span>
            </>
          ))}
        <span className="flex-1" />
        <label className="inline-flex cursor-pointer items-center gap-2 text-ink-2 touch:min-h-10">
          <input type="checkbox" checked={onlyChanges} onChange={(e) => setOnlyChanges(e.target.checked)} className="accent-[var(--ink)]" />
          {t('doc.onlyChanges')}
        </label>
      </div>

      {!rows ? (
        <Skeleton className="h-96" />
      ) : (
        <article className="rounded-lg border border-rule bg-sheet px-5 py-8 sm:px-12 sm:py-10">
          {rows.length === 0 ? (
            <p className="text-muted">{t('doc.emptyBody')}</p>
          ) : (
            <div className="legal mx-auto">
              {rows.map((r, i) => {
                if (r.kind === 'same')
                  return onlyChanges ? null : (
                    <BlockEl key={i} tag={r.block.tag} className="text-ink-2">
                      {r.block.text}
                    </BlockEl>
                  )
                if (r.kind === 'changed')
                  return (
                    <BlockEl key={i} tag={r.tag} className="border-l-2 border-amber/60 pl-3 -ml-[14px]">
                      {r.parts.map((p, j) => (p.added ? <ins key={j}>{p.value}</ins> : p.removed ? <del key={j}>{p.value}</del> : <span key={j}>{p.value}</span>))}
                    </BlockEl>
                  )
                return (
                  <BlockEl key={i} tag={r.block.tag} className={cn('border-l-2 pl-3 -ml-[14px]', r.kind === 'added' ? 'border-seal/60' : 'border-rose/60')}>
                    {r.kind === 'added' ? <ins>{r.block.text}</ins> : <del>{r.block.text}</del>}
                  </BlockEl>
                )
              })}
            </div>
          )}
        </article>
      )}
    </div>
  )
}
