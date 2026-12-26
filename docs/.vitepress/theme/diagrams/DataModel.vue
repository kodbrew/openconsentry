<script setup lang="ts">
// System overview, "Data at a glance": the tables and how they hang together.
import DgFigure from './DgFigure.vue'
import DgBox from './DgBox.vue'
import DgText from './DgText.vue'

type Row = { items: string[]; note?: string[]; noteNarrow?: string[] }

const shared: Row[] = [
  {
    items: ['documents', 'versions', 'contents'],
    note: ['one per language, frozen when published'],
    noteNarrow: ['one per language,', 'frozen when published'],
  },
  { items: ['gates', 'gate_documents'], note: ['required / optional'] },
  { items: ['api_keys'], note: ['app | scoped | import'] },
  { items: ['members', 'users'] },
]
const perMode: Row[] = [
  { items: ['customers', 'customer_documents'], note: ['current state, derived'] },
  { items: ['consent_events', 'event_personal'], note: ['erasable raw values'] },
  { items: ['chain_heads'], note: ['head of the evidence chain'] },
]

type Opts = {
  charW: number // width of one code character
  pad: number // horizontal padding inside a box
  gap: number // space between boxes in a row
  h: number // box height
  noteBelow: boolean // narrow: notes go under the last box, wide: to its right
  noteLh: number
  rowGap: number
}

function layout(rows: Row[], x0: number, y0: number, o: Opts) {
  const boxes: { x: number; y: number; w: number; label: string }[] = []
  const links: { x1: number; x2: number; y: number }[] = []
  const notes: { x: number; y: number; lines: string[] }[] = []
  const centers: number[] = []
  let y = y0
  for (const row of rows) {
    let x = x0
    let lastX = x0
    row.items.forEach((label, i) => {
      const w = Math.round(label.length * o.charW + o.pad)
      if (i > 0) links.push({ x1: x - o.gap, x2: x, y: y + o.h / 2 })
      boxes.push({ x, y, w, label })
      lastX = x
      x += w + o.gap
    })
    centers.push(y + o.h / 2)
    const lines = (o.noteBelow && row.noteNarrow) || row.note
    let rowH = o.h
    if (lines && o.noteBelow) {
      notes.push({ x: lastX, y: y + o.h + o.noteLh, lines })
      rowH += lines.length * o.noteLh + 4
    } else if (lines) {
      notes.push({ x: x - o.gap + 14, y: y + o.h / 2 + 4.5, lines })
    }
    y += rowH + o.rowGap
  }
  return { boxes, links, notes, centers, bottom: y - o.rowGap }
}

const W: Opts = { charW: 7.8, pad: 22, gap: 20, h: 30, noteBelow: false, noteLh: 18, rowGap: 16 }
const N: Opts = { charW: 7.2, pad: 18, gap: 12, h: 28, noteBelow: true, noteLh: 16, rowGap: 16 }

function build(o: Opts, top: number, spineX: number, x0: number, inset: number, labelH: number) {
  const a = layout(shared, x0, top, o)
  const frameY = a.bottom + 20
  const labelY = frameY + labelH * 0.62
  const b = layout(perMode, x0 + inset, frameY + labelH, o)
  return {
    a,
    b,
    spineX,
    x0,
    frame: { x: x0, y: frameY, h: b.bottom + 14 - frameY },
    labelY,
    branchY: labelY - 4,
  }
}

const wide = build(W, 58, 30, 48, 16, 42)
const narrow = build(N, 54, 26, 44, 14, 38)
</script>

<template>
  <DgFigure label="Diagram: the data at a glance">
    <template #desc>
      <p>A workspace holds:</p>
      <ul>
        <li>documents, each with versions, each with contents (one per language, frozen when published);</li>
        <li>gates, each with gate_documents (required or optional);</li>
        <li>api_keys (app, scoped or import);</li>
        <li>members, linked to users;</li>
        <li>
          and, per mode (live or test): customers with customer_documents (current state, derived),
          consent_events with event_personal (erasable raw values), and chain_heads (head of the evidence chain).
        </li>
      </ul>
    </template>

    <template v-for="v in [{ name: 'wide', d: wide, o: W, vw: 640, label: 13, size: 13, max: 640 }, { name: 'narrow', d: narrow, o: N, vw: 360, label: 12.5, size: 12, max: 420 }]" :key="v.name" #[v.name]>
      <svg :viewBox="`0 0 ${v.vw} ${Math.ceil(v.d.frame.y + v.d.frame.h + 8)}`" :style="{ maxWidth: v.max + 'px' }">
        <line class="link" :x1="v.d.spineX" :x2="v.d.spineX" :y1="v.name === 'wide' ? 42 : 40" :y2="v.d.branchY" />
        <line v-for="c in v.d.a.centers" :key="c" class="link" :x1="v.d.spineX" :x2="v.d.x0" :y1="c" :y2="c" />
        <line class="link" :x1="v.d.spineX" :x2="v.d.x0" :y1="v.d.branchY" :y2="v.d.branchY" />
        <DgBox
          :x="8" :y="8" :w="v.name === 'wide' ? 100 : 92" :h="v.name === 'wide' ? 34 : 32"
          kind="accent" code strong :size="v.size + 0.5" :lines="['workspace']"
        />

        <DgBox :x="v.d.frame.x" :y="v.d.frame.y" :w="v.vw - 8 - v.d.frame.x" :h="v.d.frame.h" kind="group" :r="10" />
        <DgText :x="v.d.frame.x + 14" :y="v.d.labelY" :size="v.label" strong muted :lines="['per mode (live | test)']" />

        <template v-for="part in [v.d.a, v.d.b]">
          <line v-for="(l, i) in part.links" :key="'l' + i" class="link" :x1="l.x1" :x2="l.x2" :y1="l.y" :y2="l.y" />
          <DgBox
            v-for="bx in part.boxes" :key="bx.label"
            :x="bx.x" :y="bx.y" :w="bx.w" :h="v.o.h" :r="6" code :size="v.size" :lines="[bx.label]"
          />
          <DgText
            v-for="(n, i) in part.notes" :key="'n' + i"
            :x="n.x" :y="n.y" :size="v.size" :lh="v.o.noteLh" muted :lines="n.lines"
          />
        </template>
      </svg>
    </template>
  </DgFigure>
</template>
