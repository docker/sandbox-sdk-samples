<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue';
import { Cloud, Laptop, Maximize2, RotateCw, Square } from '@lucide/vue';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import KitIcon from './KitIcon.vue';

const props = defineProps({ kit: Object, run: Object, releasing: Boolean });
const emit = defineEmits(['release']);
const terminal = ref(null);
const status = ref('Connecting');
const message = ref('');
const viewport = ref(null);
const expanded = ref(false);
const endRunDialog = ref(null);
const isCloud = computed(() => props.run.target === 'cloud');
const encoder = new TextEncoder();
let socket;
let xterm;
let resize;
const fit = new FitAddon();

function sendSize() {
  if (socket?.readyState === WebSocket.OPEN) {
    socket.send(JSON.stringify({
      type: 'resize', cols: Math.min(xterm.cols, 500), rows: Math.min(xterm.rows, 500),
    }));
  }
}

function send(data) {
  if (status.value === 'Live' && socket?.readyState === WebSocket.OPEN) {
    socket.send(encoder.encode(data));
  }
}

function connect(fresh = false) {
  if (socket) {
    socket.onclose = null;
    socket.close();
  }
  status.value = 'Connecting';
  message.value = '';
  xterm.reset();
  const scheme = location.protocol === 'https:' ? 'wss:' : 'ws:';
  const suffix = fresh ? '?new=1' : '';
  const session = new WebSocket(`${scheme}//${location.host}/api/kits/${props.kit.id}/runs/${props.run.target}/terminal${suffix}`);
  socket = session;
  session.binaryType = 'arraybuffer';
  session.onopen = () => { if (socket === session) sendSize(); };
  session.onmessage = ({ data }) => {
    if (socket !== session) return;
    if (data instanceof ArrayBuffer) {
      xterm.write(new Uint8Array(data));
      return;
    }
    const event = JSON.parse(data);
    if (event.type === 'ready') {
      status.value = 'Live';
    } else if (event.type === 'exit') {
      status.value = 'Ended';
      message.value = `Session exited with code ${event.exit_code}.`;
    } else if (event.type === 'error') {
      status.value = 'Disconnected';
      message.value = event.message;
    }
  };
  session.onclose = () => {
    if (socket !== session) return;
    if (status.value === 'Connecting' || status.value === 'Live') {
      status.value = 'Disconnected';
      message.value = 'The connection closed. Reconnect to reopen this session.';
    }
  };
  xterm.focus();
}

function confirmEndRun() {
  endRunDialog.value.close();
  emit('release');
}

function toggleSize() {
  expanded.value = !expanded.value;
  nextTick(() => fit.fit());
}

onMounted(() => {
  xterm = new Terminal({
    fontFamily: '"IBM Plex Mono", monospace', fontSize: 13, lineHeight: 1.24,
    scrollback: 10000, cursorBlink: true, overviewRuler: { width: 0 },
    theme: {
      background: '#14162b', foreground: '#e5e5fb', cursor: '#bac1ff',
      selectionBackground: '#465bff70', black: '#1e2039', brightBlack: '#6f7397',
      blue: '#7d8bff', brightBlue: '#aeb8ff', green: '#79e9ae', cyan: '#83e0ff',
    },
  });
  xterm.loadAddon(fit);
  xterm.open(terminal.value);
  xterm.onData(send);
  xterm.onResize(sendSize);
  resize = new ResizeObserver(() => fit.fit());
  resize.observe(viewport.value);
  fit.fit();
  connect();
});

onBeforeUnmount(() => {
  resize?.disconnect();
  if (socket) {
    socket.onclose = null;
    socket.close();
    socket = null;
  }
  xterm?.dispose();
});
</script>

<template>
  <section class="workbench" aria-label="Sandbox workbench" :class="{ expanded }">
    <header class="workbench-head">
      <div class="workbench-title">
        <KitIcon :kit-id="kit.id" />
        <div>
          <div class="workbench-heading">
            <h2>{{ kit.name }} session</h2>
            <span class="target-tag" :class="{ 'target-cloud': isCloud }">
              <component :is="isCloud ? Cloud : Laptop" :size="17" aria-hidden="true" />
              {{ isCloud ? 'Cloud sandbox' : 'Local sandbox' }}
            </span>
          </div>
          <code>{{ run.sandbox_id }}</code>
        </div>
      </div>
      <div class="workbench-actions">
        <button class="icon-button" type="button" @click="toggleSize" :aria-label="expanded ? 'Reduce terminal height' : 'Expand terminal height'"><Maximize2 :size="17" /></button>
        <button class="danger" type="button" :disabled="releasing" @click="endRunDialog.showModal()"><Square :size="14" /> {{ releasing ? 'Ending…' : 'End run' }}</button>
      </div>
    </header>
    <div class="terminal-status" role="status">
      <span class="status-dot" :class="{ live: status === 'Live' }"></span>{{ status }}
      <span v-if="message" class="terminal-message">{{ message }}</span>
      <button v-if="status === 'Disconnected' || status === 'Ended'" class="reconnect" type="button" @click="connect(status === 'Ended')">
        <RotateCw :size="14" /> {{ status === 'Ended' ? 'New session' : 'Reconnect' }}
      </button>
    </div>
    <div class="terminal-viewport" ref="viewport"><div ref="terminal" class="terminal-mount" aria-label="Sandbox terminal"></div></div>
    <dialog ref="endRunDialog" class="end-run-dialog" aria-labelledby="end-run-title" aria-describedby="end-run-description">
      <h3 id="end-run-title">End this run?</h3>
      <p id="end-run-description">This will delete the {{ isCloud ? 'cloud' : 'local' }} sandbox and close its session.</p>
      <form method="dialog" class="end-run-actions">
        <button class="secondary" type="submit" autofocus>Cancel</button>
        <button class="danger" type="button" @click="confirmEndRun">End run</button>
      </form>
    </dialog>
  </section>
</template>
