<script setup lang="ts">
// Evidence, "The chain": each event's hash becomes the next event's prev_hash.
import DgFigure from './DgFigure.vue'
import DgBox from './DgBox.vue'
import DgText from './DgText.vue'
import DgArrow from './DgArrow.vue'

// prev is the number of the hash this event points back to (none for the first).
const events = [
  { n: '1', prev: '' },
  { n: '2', prev: '1' },
  { n: '3', prev: '2' },
]
</script>

<template>
  <DgFigure label="Diagram: the evidence chain">
    <template #desc>
      <p>Three events in a chain:</p>
      <ul>
        <li>Event 1: canonical 1 (with prev_hash = 000…) is hashed with SHA-256 into h1.</li>
        <li>Event 2: canonical 2 (with prev_hash = h1) is hashed with SHA-256 into h2.</li>
        <li>Event 3: canonical 3 (with prev_hash = h2) is hashed with SHA-256 into h3.</li>
      </ul>
      <p>Each event's hash is the next event's prev_hash.</p>
    </template>

    <template #wide>
      <svg viewBox="0 0 640 218" style="max-width: 640px">
        <template v-for="(e, i) in events" :key="e.n">
          <DgBox :x="10 + i * 216" :y="10" :w="186" :h="200" kind="group" :r="10" />
          <DgText :x="24 + i * 216" :y="34" :size="13" strong muted :lines="[`event ${e.n}`]" />
          <DgBox :x="20 + i * 216" :y="46" :w="166" :h="62" :r="6" />
          <text :x="103 + i * 216" y="71" text-anchor="middle" font-size="13.5" class="t-code">canonical<tspan class="sub" dy="3">{{ e.n }}</tspan></text>
          <text :x="103 + i * 216" y="93" text-anchor="middle" font-size="12" class="t-code t-muted">prev_hash = <template v-if="e.prev">h<tspan class="sub" dy="3">{{ e.prev }}</tspan></template><template v-else>000…</template></text>
          <DgArrow :points="[[103 + i * 216, 108], [103 + i * 216, 158]]" />
          <DgText :x="111 + i * 216" :y="137" :size="12" code muted :lines="['sha256']" />
          <DgBox :x="58 + i * 216" :y="158" :w="90" :h="36" :r="6" kind="accent" />
          <text :x="103 + i * 216" y="181" text-anchor="middle" font-size="14" class="t-code">h<tspan class="sub" dy="3">{{ e.n }}</tspan></text>
          <DgArrow
            v-if="i < events.length - 1"
            accent
            :points="[[148 + i * 216, 176], [211 + i * 216, 176], [211 + i * 216, 89], [236 + i * 216, 89]]"
          />
        </template>
      </svg>
    </template>

    <template #narrow>
      <svg viewBox="0 0 360 432" style="max-width: 420px">
        <template v-for="(e, i) in events" :key="e.n">
          <DgBox :x="8" :y="8 + i * 148" :w="344" :h="120" kind="group" :r="10" />
          <DgText :x="22" :y="30 + i * 148" :size="13" strong muted :lines="[`event ${e.n}`]" />
          <DgBox :x="22" :y="40 + i * 148" :w="164" :h="60" :r="6" />
          <text x="104" :y="64 + i * 148" text-anchor="middle" font-size="13.5" class="t-code">canonical<tspan class="sub" dy="3">{{ e.n }}</tspan></text>
          <text x="104" :y="86 + i * 148" text-anchor="middle" font-size="12" class="t-code t-muted">prev_hash = <template v-if="e.prev">h<tspan class="sub" dy="3">{{ e.prev }}</tspan></template><template v-else>000…</template></text>
          <DgText :x="219" :y="62 + i * 148" anchor="middle" :size="12" code muted :lines="['sha256']" />
          <DgArrow :points="[[186, 70 + i * 148], [252, 70 + i * 148]]" />
          <DgBox :x="252" :y="52 + i * 148" :w="84" :h="36" :r="6" kind="accent" />
          <text x="294" :y="75 + i * 148" text-anchor="middle" font-size="14" class="t-code">h<tspan class="sub" dy="3">{{ e.n }}</tspan></text>
          <DgArrow
            v-if="i < events.length - 1"
            accent
            :points="[[294, 88 + i * 148], [294, 138 + i * 148], [104, 138 + i * 148], [104, 188 + i * 148]]"
          />
        </template>
      </svg>
    </template>
  </DgFigure>
</template>
