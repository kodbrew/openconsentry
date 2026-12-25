/**
 * Everything that is wrong with the layout of the page as it is now, one line per problem. It runs in the browser, so
 * it uses nothing from outside this function.
 */
export function inspect({ phone, touch }: { phone: boolean; touch: boolean }): string[] {
  // The only elements that may scroll sideways, each inside itself: code, the editor's toolbar, the language tabs, a
  // legal text with a wide table, and the text of the customer's reader. On a wide screen also a table of the panel.
  const scrollers = ['pre', '[role=toolbar]', '[role=tablist]', '.legal', '.ocp-rbody', ...(phone ? [] : [':has(> table)'])].join()
  // The only texts a phone may cut: the workspace's name in the header and the switcher (the overview's title has it
  // whole), a select's chosen option (its list has it whole), and the reader's title bar.
  const cuttable = 'header *, aside *, [role=dialog] > div > button *, button[role=combobox] *, .ocp-rhead h1'

  const width = document.documentElement.clientWidth
  const height = window.innerHeight
  const out = new Set<string>()
  const name = (el: Element) => {
    const label = el.getAttribute('aria-label') || (el.textContent ?? '').trim().replace(/\s+/g, ' ')
    const cls = typeof el.className === 'string' ? el.className.split(' ').slice(0, 4).join('.') : ''
    return `<${el.tagName.toLowerCase()}${el.getAttribute('role') ? ` role=${el.getAttribute('role')}` : ''}${cls ? ` .${cls}` : ''}> "${label.slice(0, 50)}"`
  }
  const style = (el: Element) => getComputedStyle(el)
  const scrolls = (el: Element) => /auto|scroll/.test(style(el).overflowX)
  const clips = (el: Element) => /hidden|clip/.test(style(el).overflowX)
  /** Hidden for the eye but not for a screen reader. */
  const srOnly = (el: Element | null): boolean => !!el && (style(el).clipPath === 'inset(50%)' || style(el).clip === 'rect(0px, 0px, 0px, 0px)' || srOnly(el.parentElement))

  const root = document.documentElement
  if (root.scrollWidth > root.clientWidth) out.add(`the page scrolls sideways: ${root.scrollWidth}px in ${root.clientWidth}px`)

  const all = [...document.body.querySelectorAll('*')].filter((el) => {
    if (el.closest('svg') && el.tagName.toLowerCase() !== 'svg') return false
    const r = el.getBoundingClientRect()
    return r.width > 0 && r.height > 0 && style(el).visibility !== 'hidden' && !srOnly(el)
  })

  for (const el of all) {
    const r = el.getBoundingClientRect()
    if (scrolls(el) && el.scrollWidth > el.clientWidth + 1 && !el.matches(scrollers)) {
      out.add(`scrolls sideways (${el.scrollWidth}px in ${el.clientWidth}px): ${name(el)}`)
    }
    // Text that is cut: by an ellipsis or a box that hides what does not fit.
    if (phone && clips(el) && el.scrollWidth > el.clientWidth + 1 && el.textContent?.trim() && !el.matches(cuttable)) {
      out.add(`text is cut (${el.scrollWidth}px in ${el.clientWidth}px): ${name(el)}`)
    }
    // The outermost element is enough.
    const around = el.parentElement!.getBoundingClientRect()
    if ((r.left < -0.5 && around.left >= -0.5) || (r.right > width + 0.5 && around.right <= width + 0.5)) {
      let up = el.parentElement
      while (up && up !== document.body && !scrolls(up) && !clips(up)) up = up.parentElement
      // Inside a scroller or a clipping box the checks above decide.
      if (!up || up === document.body) out.add(`sticks out of the screen (${Math.round(r.left)} to ${Math.round(r.right)} of ${width}): ${name(el)}`)
    }
    if (!phone) continue
    // Content wider or taller than the box around it, inside the screen: it covers its neighbour.
    if (el.matches('section, li, td, article, button, [role=dialog], .test-band') && !scrolls(el) && !clips(el)) {
      for (const kid of el.querySelectorAll('*')) {
        const k = kid.getBoundingClientRect()
        if (k.width === 0 || srOnly(kid) || kid.closest('svg') || style(kid).position === 'absolute') continue
        let up = kid.parentElement
        while (up && up !== el && !scrolls(up) && !clips(up)) up = up.parentElement
        if (up === el && (k.right > r.right + 1.5 || k.left < r.left - 1.5 || k.bottom > r.bottom + 1.5 || k.top < r.top - 1.5)) out.add(`sticks out of its box: ${name(kid)} in ${name(el)}`)
      }
    }
  }

  // Dialogs, menus and lists fit the screen's height, and what does not fit scrolls inside.
  for (const box of document.querySelectorAll('[role=dialog], [role=menu], [role=listbox]')) {
    const r = box.getBoundingClientRect()
    // On a wide screen the test's own scrolling can leave an open menu's button outside the screen.
    if (!phone && !box.matches('[role=dialog]')) continue
    if (r.height > 0 && (r.top < -0.5 || r.bottom > height + 0.5) && !box.parentElement?.closest('[role=dialog]')) {
      out.add(`does not fit the height (${Math.round(r.top)} to ${Math.round(r.bottom)} of ${height}): ${name(box)}`)
    }
  }
  // The mark of a variable in the text is one sign.
  for (const el of document.querySelectorAll('.oc-chip-brace')) {
    if (el.getBoundingClientRect().height > 1.9 * parseFloat(style(el).fontSize)) out.add(`the sign of a variable is on two lines: ${name(el.parentElement!)}`)
  }

  // What sticks to the top of the page: each one below the other, wherever the page is scrolled to. One that its own
  // container pushes out is above its place, and may slide under the others.
  const bars = all.filter((el) => style(el).position === 'sticky' && !el.parentElement!.closest('[role=dialog], [role=toolbar]'))
  if (!document.querySelector('[role=dialog], [role=menu], [role=listbox]')) {
    const before = window.scrollY
    for (let y = 0, step = height / 3; y <= root.scrollHeight - height + step; y += step) {
      window.scrollTo(0, y)
      const stuck = bars.map((el) => ({ el, r: el.getBoundingClientRect(), top: parseFloat(style(el).top) })).filter((b) => Math.abs(b.r.top - b.top) < 1)
      for (const a of stuck) {
        for (const b of stuck) {
          const over = Math.min(a.r.bottom, b.r.bottom) - Math.max(a.r.top, b.r.top)
          if (a.r.top < b.r.top && over > 1 && !a.el.contains(b.el)) out.add(`${name(a.el)} covers ${Math.round(over)}px of ${name(b.el)}`)
        }
      }
    }
    window.scrollTo(0, before)
  }
  if (!touch) return [...out]

  // Fingers: 40px high, or an invisible area around it that is. Links inside a sentence are exempt.
  const modal = [...document.querySelectorAll('[role=dialog], [role=menu], [role=listbox]')].pop()
  const targets = 'a[href], button, summary, select, input, textarea, [role=menuitem], [role=option], [role=switch], [role=radio], [role=tab]'
  for (const el of all) {
    if (!el.matches(targets) || el.closest('.legal, .ocp, [data-sonner-toaster], [aria-hidden=true]') || (modal && !modal.contains(el))) continue
    const input = el as HTMLInputElement
    if (el.matches('p a')) continue
    // iOS zooms in on a field with smaller text.
    if (el.matches('textarea, input:not([type=checkbox], [type=radio], [type=range], [type=color])') && parseFloat(style(el).fontSize) < 16) {
      out.add(`field text under 16px (${style(el).fontSize}): ${name(el)}`)
    }
    // A checkbox and its label are one target.
    const box = el.matches('input, [role=switch]') ? (input.closest('label') ?? el) : el
    if (box.getBoundingClientRect().height >= 39.5 || el.matches(':disabled')) continue
    el.scrollIntoView({ block: 'center', inline: 'center' })
    const r = el.getBoundingClientRect()
    const x = r.left + r.width / 2
    const y = r.top + r.height / 2
    const hit = (dy: number) => {
      const at = document.elementFromPoint(x, y + dy)
      return !!at && box.contains(at)
    }
    if (!hit(-19) || !hit(19)) out.add(`touch target under 40px (${Math.round(r.height)}px): ${name(el)}`)
  }
  return [...out]
}

/** The controls of the open dialog that cannot be pressed, however it is scrolled: for a screen that is very low. */
export function unreachable(): string[] {
  const dialog = [...document.querySelectorAll('[role=dialog]')].pop()
  if (!dialog || document.querySelector('[role=menu], [role=listbox]')) return []
  return [...dialog.querySelectorAll('a[href], button, input, textarea')].flatMap((el) => {
    // A select's own field, and a control that is hidden or off.
    if (el.closest('[aria-hidden=true]') || el.matches(':disabled') || el.getClientRects().length === 0) return []
    el.scrollIntoView({ block: 'center', inline: 'center' })
    // A script can scroll a box that only hides what does not fit; a finger cannot.
    for (let up = el.parentElement; up; up = up.parentElement) if (/hidden|clip/.test(getComputedStyle(up).overflowY)) up.scrollTop = 0
    const r = el.getBoundingClientRect()
    const at = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)
    return at && (el.contains(at) || el.closest('label')?.contains(at)) ? [] : [`cannot be reached: "${(el.getAttribute('aria-label') || el.textContent || el.id).trim().slice(0, 50)}"`]
  })
}

/**
 * The tables of the page with data. `rows` is what each cell shows, its text and its controls, so that widths can be
 * compared; `problems` is what is wrong with them at this width. `state` has the columns that tell a row's state.
 */
export function inspectTables({ phone, state }: { phone: boolean; state?: (string | number)[][] }): { rows: string[][][]; problems: string[] } {
  const problems = new Set<string>()
  const seen = (el: Element | null): boolean => {
    for (let up = el; up; up = up.parentElement) {
      const s = getComputedStyle(up)
      if (s.display === 'none' || s.visibility === 'hidden' || s.clipPath === 'inset(50%)') return false
    }
    return !!el
  }
  const squash = (s: string | null) => (s ?? '').replace(/\s+/g, '')
  const shown = (el: Element) => {
    let text = ''
    for (const w = document.createTreeWalker(el, NodeFilter.SHOW_TEXT); w.nextNode(); ) if (seen(w.currentNode.parentElement)) text += w.currentNode.textContent
    const controls = [...el.querySelectorAll('a, button')].filter(seen).map((c) => c.getAttribute('aria-label') || squash(c.textContent))
    return [squash(text), ...controls].join('|')
  }
  const tables = [...document.querySelectorAll('table[role=table]')].filter((t) => !t.querySelector('tbody[aria-busy]'))
  const rows = tables.map((table, n) => {
    const heads = [...table.querySelectorAll('th')].map((h) => h.textContent ?? '')
    const box = table.parentElement!
    box.scrollLeft = 0
    const visible = box.getBoundingClientRect()
    return [...table.querySelectorAll('tbody tr')].map((row) => {
      // A row is as tall as what it shows: nowhere more empty height than the space around a cell or between two lines.
      const filled = [...row.children].filter((cell) => cell.lastElementChild!.childNodes.length > 0).map((cell) => {
        const range = document.createRange()
        range.selectNodeContents(cell.lastElementChild!)
        return range.getBoundingClientRect()
      })
      const box = row.getBoundingClientRect()
      let end = box.top
      let empty = 0
      for (const r of [...filled.sort((a, b) => a.top - b.top), { top: box.bottom, bottom: box.bottom }]) {
        empty = Math.max(empty, r.top - end)
        end = Math.max(end, r.bottom)
      }
      if (empty > 16) problems.add(`${Math.round(empty)}px of the row's height is empty: "${row.textContent?.slice(0, 30)}"`)
      return [...row.children].map((cell, i) => {
        const value = cell.lastElementChild!
        const label = cell.children.length > 1 ? cell.firstElementChild! : null
        const what = `${heads[i] || `column ${i + 1}`} of "${row.textContent?.slice(0, 30)}"`
        if (phone && value.childNodes.length > 0) {
          if (!seen(value) || value.getBoundingClientRect().height === 0) problems.add(`not visible: ${what}`)
          if (label && (!seen(label) || label.textContent !== heads[i])) problems.add(`labelled "${label.textContent}", not visibly "${heads[i]}": ${what}`)
        }
        const r = cell.getBoundingClientRect()
        if (state?.[n]?.some((s) => s === i || s === heads[i]) && (r.left < visible.left - 0.5 || r.right > visible.right + 0.5)) {
          problems.add(`only visible after scrolling sideways (${Math.round(r.right - visible.right)}px): ${what}`)
        }
        return shown(value)
      })
    })
  })
  return { rows, problems: [...problems] }
}
