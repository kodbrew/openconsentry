<script setup lang="ts">
// System overview, "Who talks to it": callers, routes and dependencies.
import DgFigure from './DgFigure.vue'
import DgBox from './DgBox.vue'
import DgText from './DgText.vue'
import DgArrow from './DgArrow.vue'

const routes = [
  { path: '/v1/…', what: 'public API (secret keys)', client: 'Your backend' },
  { path: '/v1/client/…', what: 'client API (client tokens)', client: 'Browser / app' },
  { path: '/api/…, /', what: 'panel API + panel (sessions)', client: 'Panel users' },
]
</script>

<template>
  <DgFigure label="Diagram: who talks to OpenConsentry">
    <template #desc>
      <p>Who talks to OpenConsentry:</p>
      <ul>
        <li>Your backend calls <code>/v1/…</code>, the public API, with secret keys.</li>
        <li>Browsers and apps call <code>/v1/client/…</code>, the client API, with client tokens.</li>
        <li>Panel users use <code>/api/…</code> and <code>/</code>, the panel API and the panel, with sessions.</li>
        <li>OpenConsentry also serves <code>/healthz</code>, <code>/readyz</code> and <code>/v1/health</code>.</li>
        <li>OpenConsentry stores its data in PostgreSQL.</li>
        <li>It signs panel users in through an OIDC provider such as Authentik or Keycloak.</li>
        <li>Optionally, it sends traces to an OpenTelemetry collector.</li>
      </ul>
    </template>

    <template #wide>
      <svg viewBox="0 0 640 338" style="max-width: 640px">
        <DgBox :x="160" :y="8" :w="340" :h="228" kind="accent" :r="10" />
        <DgText :x="330" :y="34" anchor="middle" strong :lines="['OpenConsentry']" />
        <template v-for="(r, i) in routes" :key="r.path">
          <line class="sep" x1="161" :x2="499" :y1="50 + i * 46" :y2="50 + i * 46" />
          <DgText :x="176" :y="78 + i * 46" :size="13" code :lines="[r.path]" />
          <DgText :x="300" :y="78 + i * 46" :size="13.5" :lines="[r.what]" />
          <DgBox :x="0" :y="55 + i * 46" :w="118" :h="36" :lines="[r.client]" />
          <DgArrow :points="[[118, 73 + i * 46], [160, 73 + i * 46]]" />
        </template>
        <line class="sep" x1="161" x2="499" y1="188" y2="188" />
        <DgText :x="176" :y="216" :size="13" code muted :lines="['/healthz /readyz /v1/health']" />

        <DgArrow :points="[[500, 122], [540, 122]]" />
        <path class="shape" d="M540 104 V142 A50 8 0 0 0 640 142 V104" />
        <ellipse class="shape" cx="590" cy="104" rx="50" ry="8" />
        <DgText :x="590" :y="134" anchor="middle" :lines="['PostgreSQL']" />

        <DgArrow :points="[[238, 236], [238, 290]]" />
        <DgText :x="246" :y="268" :size="13" muted :lines="['OIDC sign-in']" />
        <DgBox :x="138" :y="290" :w="200" :h="40" :lines="['Authentik / Keycloak …']" />
        <DgArrow :points="[[451, 236], [451, 290]]" dashed />
        <DgText :x="459" :y="268" :size="13" muted :lines="['traces (optional)']" />
        <DgBox :x="356" :y="290" :w="190" :h="40" :lines="['OpenTelemetry collector']" />
      </svg>
    </template>

    <template #narrow>
      <svg viewBox="0 0 360 348" style="max-width: 420px">
        <DgBox :x="126" :y="8" :w="230" :h="228" kind="accent" :r="10" />
        <DgText :x="241" :y="33" anchor="middle" strong :lines="['OpenConsentry']" />
        <template v-for="(r, i) in routes" :key="r.path">
          <line class="sep" x1="127" x2="355" :y1="48 + i * 50" :y2="48 + i * 50" />
          <DgText :x="138" :y="69 + i * 50" :size="13" code :lines="[r.path]" />
          <DgText :x="138" :y="87 + i * 50" :size="12.5" muted :lines="[r.what]" />
          <DgBox :x="2" :y="55 + i * 50" :w="96" :h="36" :size="12.5" :lines="[r.client]" />
          <DgArrow :points="[[98, 73 + i * 50], [126, 73 + i * 50]]" />
        </template>
        <line class="sep" x1="127" x2="355" y1="198" y2="198" />
        <DgText :x="138" :y="221" :size="12" code muted :lines="['/healthz /readyz /v1/health']" />

        <DgArrow :points="[[126, 216], [50, 216], [50, 292]]" />
        <path class="shape" d="M4 300 V334 A46 7 0 0 0 96 334 V300" />
        <ellipse class="shape" cx="50" cy="300" rx="46" ry="7" />
        <DgText :x="50" :y="326" anchor="middle" :size="13" :lines="['PostgreSQL']" />

        <DgArrow :points="[[181, 236], [181, 292]]" />
        <rect class="knock" x="141" y="256" width="80" height="18" />
        <DgText :x="181" :y="269" anchor="middle" :size="12" muted :lines="['OIDC sign-in']" />
        <DgBox :x="126" :y="292" :w="110" :h="48" :size="13" :lh="17" :lines="['Authentik /', 'Keycloak …']" />
        <DgArrow :points="[[301, 236], [301, 292]]" dashed />
        <rect class="knock" x="249" y="256" width="104" height="18" />
        <DgText :x="301" :y="269" anchor="middle" :size="12" muted :lines="['traces (optional)']" />
        <DgBox :x="246" :y="292" :w="110" :h="48" :size="13" :lh="17" :lines="['OpenTelemetry', 'collector']" />
      </svg>
    </template>
  </DgFigure>
</template>
