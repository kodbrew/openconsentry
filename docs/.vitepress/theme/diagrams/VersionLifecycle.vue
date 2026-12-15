<script setup lang="ts">
// Documents, "The life of a version": states of a version and what moves it on.
import DgFigure from './DgFigure.vue'
import DgBox from './DgBox.vue'
import DgText from './DgText.vue'
import DgArrow from './DgArrow.vue'
</script>

<template>
  <DgFigure label="Diagram: the life of a version">
    <template #desc>
      <p>The life of a version:</p>
      <ul>
        <li>A draft becomes scheduled when it is published.</li>
        <li>A scheduled version comes into effect when its effective date passes.</li>
        <li>A version in effect becomes superseded when a newer one takes effect.</li>
        <li>A draft can be discarded, but only when an earlier version is published.</li>
      </ul>
    </template>

    <template #wide>
      <svg viewBox="0 16 640 134" style="max-width: 640px">
        <DgBox :x="8" :y="44" :w="72" :h="36" :r="18" :lines="['draft']" />
        <DgArrow :points="[[80, 62], [144, 62]]" />
        <DgText :x="112" :y="53" anchor="middle" :size="12.5" muted :lines="['publish']" />
        <DgBox :x="144" :y="44" :w="96" :h="36" :r="18" :lines="['scheduled']" />
        <DgArrow :points="[[240, 62], [340, 62]]" />
        <DgText :x="290" :y="35" anchor="middle" :size="12.5" :lh="16" muted :lines="['effective date', 'passes']" />
        <DgBox :x="340" :y="44" :w="88" :h="36" :r="18" kind="accent" strong :lines="['in effect']" />
        <DgArrow :points="[[428, 62], [528, 62]]" />
        <DgText :x="478" :y="35" anchor="middle" :size="12.5" :lh="16" muted :lines="['newer one', 'takes effect']" />
        <DgBox :x="528" :y="44" :w="104" :h="36" :r="18" :lines="['superseded']" />

        <DgArrow :points="[[44, 80], [44, 124]]" />
        <DgText :x="54" :y="106" :size="13" :lines="['discard']" />
        <circle class="ring" cx="44" cy="134" r="9" />
        <circle class="dot" cx="44" cy="134" r="4.5" />
        <DgText :x="62" :y="139" :size="12.5" muted :lines="['only when an earlier version is published']" />
      </svg>
    </template>

    <template #narrow>
      <svg viewBox="0 0 360 340" style="max-width: 420px">
        <DgBox :x="10" :y="8" :w="120" :h="36" :r="18" :lines="['draft']" />
        <DgArrow :points="[[70, 44], [70, 104]]" />
        <DgText :x="82" :y="78" :size="12.5" muted :lines="['publish']" />
        <DgBox :x="10" :y="104" :w="120" :h="36" :r="18" :lines="['scheduled']" />
        <DgArrow :points="[[70, 140], [70, 200]]" />
        <DgText :x="82" :y="174" :size="12.5" muted :lines="['effective date passes']" />
        <DgBox :x="10" :y="200" :w="120" :h="36" :r="18" kind="accent" strong :lines="['in effect']" />
        <DgArrow :points="[[70, 236], [70, 296]]" />
        <DgText :x="82" :y="270" :size="12.5" muted :lines="['newer one takes effect']" />
        <DgBox :x="10" :y="296" :w="120" :h="36" :r="18" :lines="['superseded']" />

        <DgArrow :points="[[130, 26], [186, 26]]" />
        <DgText :x="158" :y="18" anchor="middle" :size="13" :lines="['discard']" />
        <circle class="ring" cx="196" cy="26" r="9" />
        <circle class="dot" cx="196" cy="26" r="4.5" />
        <DgText :x="214" :y="21" :size="12.5" :lh="16" muted :lines="['only when an earlier', 'version is published']" />
      </svg>
    </template>
  </DgFigure>
</template>
