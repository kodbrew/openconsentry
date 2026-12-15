<script setup lang="ts">
// Guide, "What happens at a gate": your app and OpenConsentry at a gate.
import DgFigure from './DgFigure.vue'
import DgBox from './DgBox.vue'
import DgText from './DgText.vue'
import DgArrow from './DgArrow.vue'
</script>

<template>
  <DgFigure label="Diagram: what happens at a gate">
    <template #desc>
      <p>Sequence between your app and OpenConsentry:</p>
      <ol>
        <li>A user, user-42, wants to sign up. Your app calls <code>checkGate('signup', user-42)</code>.</li>
        <li>For each document in the gate, OpenConsentry works out which version is in effect now, and which one user-42 last accepted.</li>
        <li>OpenConsentry answers <code>allow</code>, or <code>consent_required</code> plus the documents to show (title, text, version, fingerprint).</li>
        <li>If the answer is <code>allow</code>, your app continues. Otherwise it shows the documents.</li>
        <li>The user ticks the boxes, and your app calls <code>record(decisions)</code>.</li>
        <li>OpenConsentry checks each decision is for the version in effect and the text shown, stores the evidence, and answers again: <code>allow</code>.</li>
        <li>Your app continues.</li>
      </ol>
    </template>

    <template #wide>
      <svg viewBox="0 0 640 616" style="max-width: 640px">
        <line class="lifeline" x1="110" y1="48" x2="110" y2="606" />
        <line class="lifeline" x1="350" y1="48" x2="350" y2="606" />
        <DgBox :x="40" :y="8" :w="140" :h="40" :lines="['Your app']" strong />
        <DgBox :x="270" :y="8" :w="160" :h="40" kind="accent" :lines="['OpenConsentry']" strong />

        <DgBox :x="10" :y="66" :w="200" :h="32" kind="note" :size="13.5" :lines="['“user-42 wants to sign up”']" />

        <rect class="activation" x="345" y="140" width="10" height="96" rx="2" />
        <DgText :x="228" :y="130" anchor="middle" :size="13" code :lines="[`checkGate('signup', user-42)`]" />
        <DgArrow :points="[[110, 140], [345, 140]]" />
        <DgBox
          :x="368" :y="140" :w="268" :h="72" kind="note" align="start" :size="13.5" :lh="19"
          :lines="['For each document in the gate:', 'which version is in effect now,', 'and which did user-42 last accept?']"
        />
        <DgText :x="228" :y="226" anchor="middle" :size="13.5" :lines="[[{ c: 'allow' }, ' or ', { c: 'consent_required' }]]" />
        <DgArrow :points="[[345, 236], [110, 236]]" dashed />
        <DgText
          :x="228" :y="256" anchor="middle" :size="13" :lh="18" muted
          :lines="['+ the documents to show', '(title, text, version, fingerprint)']"
        />

        <DgBox
          :x="4" :y="292" :w="236" :h="52" kind="note" align="start" :size="13.5" :lh="19"
          :lines="[['If ', { c: 'allow' }, ': continue.'], 'Otherwise: show the documents.']"
        />
        <DgBox :x="25" :y="362" :w="170" :h="32" kind="note" :size="13.5" :lines="['user ticks the boxes']" />

        <rect class="activation" x="345" y="440" width="10" height="100" rx="2" />
        <DgText :x="228" :y="430" anchor="middle" :size="13" code :lines="['record(decisions)']" />
        <DgArrow :points="[[110, 440], [345, 440]]" />
        <DgBox
          :x="368" :y="440" :w="268" :h="72" kind="note" align="start" :size="13.5" :lh="19"
          :lines="['Checks each decision is for the', 'version in effect and the text shown,', 'stores the evidence, answers again']"
        />
        <DgText :x="228" :y="530" anchor="middle" :size="13.5" :lines="[[{ c: 'allow' }]]" />
        <DgArrow :points="[[345, 540], [110, 540]]" dashed />

        <DgBox :x="55" :y="562" :w="110" :h="32" kind="note" :size="13.5" :lines="['Continue.']" />
      </svg>
    </template>

    <template #narrow>
      <svg viewBox="0 0 360 680" style="max-width: 420px">
        <line class="lifeline" x1="60" y1="48" x2="60" y2="670" />
        <line class="lifeline" x1="290" y1="48" x2="290" y2="670" />
        <DgBox :x="8" :y="8" :w="104" :h="40" :lines="['Your app']" strong />
        <DgBox :x="218" :y="8" :w="134" :h="40" kind="accent" :lines="['OpenConsentry']" strong />

        <DgBox :x="8" :y="64" :w="200" :h="32" kind="note" :size="13" :lines="['“user-42 wants to sign up”']" />

        <DgText :x="175" :y="126" anchor="middle" :size="12.5" code :lines="[`checkGate('signup', user-42)`]" />
        <DgArrow :points="[[60, 136], [290, 136]]" />
        <DgBox
          :x="118" :y="150" :w="234" :h="86" kind="note" align="start" :size="13" :lh="18"
          :lines="['For each document in the gate:', 'which version is in effect now,', 'and which did user-42', 'last accept?']"
        />
        <DgText :x="175" :y="262" anchor="middle" :size="13" :lines="[[{ c: 'allow' }, ' or ', { c: 'consent_required' }]]" />
        <DgArrow :points="[[290, 272], [60, 272]]" dashed />
        <DgText
          :x="175" :y="292" anchor="middle" :size="12" :lh="17" muted
          :lines="['+ the documents to show', '(title, text, version, fingerprint)']"
        />

        <DgBox
          :x="8" :y="326" :w="236" :h="52" kind="note" align="start" :size="13" :lh="19"
          :lines="[['If ', { c: 'allow' }, ': continue.'], 'Otherwise: show the documents.']"
        />
        <DgBox :x="8" :y="394" :w="170" :h="32" kind="note" :size="13" :lines="['user ticks the boxes']" />

        <DgText :x="175" :y="458" anchor="middle" :size="12.5" code :lines="['record(decisions)']" />
        <DgArrow :points="[[60, 468], [290, 468]]" />
        <DgBox
          :x="118" :y="482" :w="234" :h="86" kind="note" align="start" :size="13" :lh="18"
          :lines="['Checks each decision is for the', 'version in effect and the text', 'shown, stores the evidence,', 'answers again']"
        />
        <DgText :x="175" :y="594" anchor="middle" :size="13" :lines="[[{ c: 'allow' }]]" />
        <DgArrow :points="[[290, 604], [60, 604]]" dashed />

        <DgBox :x="8" :y="622" :w="110" :h="32" kind="note" :size="13" :lines="['Continue.']" />
      </svg>
    </template>
  </DgFigure>
</template>
