<script setup>
import { computed } from 'vue';
import { Box, Terminal } from '@lucide/vue';

const props = defineProps({ kitId: String });
const glyphs = {
  claude: { src: '/kits/claude.ico', color: 'peach' },
  codex: { src: '/kits/codex.svg', color: 'mint' },
  opencode: { src: '/kits/opencode.svg', color: 'lavender' },
  shell: { icon: Terminal, color: 'sky' },
};
const glyph = computed(() => Object.hasOwn(glyphs, props.kitId) ? glyphs[props.kitId] : { icon: Box, color: 'sky' });
</script>

<template>
  <div class="kit-icon" :class="glyph.color" aria-hidden="true">
    <img v-if="glyph.src" :src="glyph.src" alt="" width="29" height="29">
    <component v-else :is="glyph.icon" :size="26" :stroke-width="1.8" />
  </div>
</template>
