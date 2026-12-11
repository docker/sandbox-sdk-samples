<script setup>
import { computed, onMounted, ref } from 'vue';
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUpRight, BadgeCheck, Box, CircleDollarSign, Cloud, Laptop, LoaderCircle, PackageOpen, UserRound, X } from '@lucide/vue';
import KitIcon from './KitIcon.vue';
import Workbench from './Workbench.vue';
import Settings from './Settings.vue';

const store = ref({ catalog: [], owned: {}, runs: {}, balance: null, username: '', target_errors: {}, cloud_saved: false });
const loading = ref(true);
const error = ref('');
const page = ref('catalog');
const active = ref(null);
const pending = ref({});
let selectedLaunch;
const targets = [{ id: 'local', name: 'Local', icon: Laptop }, { id: 'cloud', name: 'Cloud', icon: Cloud }];
const coins = new Intl.NumberFormat('en-US');
const ownedKits = computed(() => store.value.catalog.filter(kit => store.value.owned[kit.id]));
const displayedKits = computed(() => page.value === 'collection' ? ownedKits.value : store.value.catalog);
const activeKit = computed(() => store.value.catalog.find(kit => kit.id === active.value?.kit));
const activeRun = computed(() => store.value.runs[active.value?.key]);
let sequence = 0;
let applied = 0;

function runKey(kit, target) { return `${kit.id}/${target}`; }
function runFor(kit, target) { return store.value.runs[runKey(kit, target)]; }
function sameTab(tab) { return page.value === tab ? 'page' : undefined; }

async function request(path, method = 'GET', payload) {
  const headers = method === 'GET' ? {} : { 'X-Sandbox-Store': '1' };
  if (payload !== undefined) headers['Content-Type'] = 'application/json';
  const response = await fetch(path, { method, headers, body: JSON.stringify(payload) });
  if (response.status === 204) return;
  const body = await response.json();
  if (!response.ok) throw new Error(body.error || 'The store could not complete that request.');
  return body;
}

async function refresh() {
  const requestID = ++sequence;
  const snapshot = await request('/api/store');
  if (requestID > applied) {
    store.value = snapshot;
    applied = requestID;
  }
}

async function changeSettings(path, method, payload) {
  await request(path, method, payload);
  await refresh();
}

async function perform(key, operation) {
  if (pending.value[key]) return;
  pending.value[key] = true;
  error.value = '';
  try {
    await operation();
  } catch (problem) {
    error.value = problem.message;
  } finally {
    delete pending.value[key];
  }
}

function select(tab) {
  selectedLaunch = undefined;
  page.value = tab;
  window.scrollTo({ top: 0 });
}

function purchase(kit) {
  perform(kit.id, async () => {
    await request(`/api/kits/${kit.id}/purchase`, 'POST');
    await refresh();
  });
}

function launch(kit, target) {
  const key = runKey(kit, target);
  if (runFor(kit, target)) {
    active.value = { kit: kit.id, key };
    select('workbench');
    return;
  }
  if (pending.value[key]) return;
  const ticket = selectedLaunch = Symbol(key);
  perform(key, async () => {
    await request(`/api/kits/${kit.id}/runs/${target}`, 'POST');
    await refresh();
    if (selectedLaunch === ticket && store.value.runs[key]) {
      active.value = { kit: kit.id, key };
      select('workbench');
    }
  });
}

function release() {
  const run = activeRun.value;
  const key = active.value.key;
  perform(key, async () => {
    await request(`/api/kits/${run.kit}/runs/${run.target}`, 'DELETE');
    await refresh();
    if (active.value?.key === key) {
      active.value = null;
      select('collection');
    }
  });
}

onMounted(async () => {
  try {
    await refresh();
  } catch (problem) {
    error.value = problem.message;
  } finally {
    loading.value = false;
  }
});
</script>

<template>
  <header class="topbar">
    <div class="topbar-inner">
      <button class="brand" type="button" @click="select('catalog')" aria-label="Docker Sandbox Supply Co. home">
        <img src="/docker.svg" alt="Docker" width="93" height="17">
        <span class="brand-divider"></span><span class="brand-name">Sandbox Supply<span class="brand-co"> Co.</span></span>
      </button>
      <nav class="tabs" aria-label="Store">
        <button type="button" @click="select('catalog')" :aria-current="sameTab('catalog')">Catalog</button>
        <button type="button" @click="select('collection')" :aria-current="sameTab('collection')">My sandboxes <span class="tab-count">{{ ownedKits.length }}</span></button>
        <button v-if="activeRun" type="button" @click="select('workbench')" :aria-current="sameTab('workbench')">Workbench</button>
        <button type="button" @click="select('settings')" :aria-current="sameTab('settings')">Settings</button>
      </nav>
      <div class="account">
        <button v-if="store.username" class="profile-button" type="button" @click="select('settings')" :title="store.username">
          <UserRound :size="15" aria-hidden="true" /><span>{{ store.username }}</span>
        </button>
        <div class="wallet" aria-live="polite">
          <CircleDollarSign :size="23" aria-hidden="true" />
          <div><strong>{{ store.balance === null ? '—' : coins.format(store.balance) }}</strong><span>Whale Coins</span></div>
        </div>
      </div>
    </div>
  </header>

  <main class="layout">
    <div v-if="error" class="alert" role="alert">
      <span>{{ error }}</span><button class="icon-button" type="button" aria-label="Dismiss error" @click="error = ''"><X :size="17" /></button>
    </div>

    <section v-if="page === 'catalog'" class="hero">
      <div class="hero-content">
        <div class="eyebrow hero-label"><span></span> THE DOCKER KIT STORE</div>
        <h1>Adopt a<br>sandbox<span>.</span></h1>
        <p>Pick up a Docker Kit with Whale Coins and launch your sandbox locally or in the cloud.</p>
        <a class="browse" href="#kits">Explore the kits <ArrowDown :size="16" /></a>
      </div>
      <div class="hero-art" aria-hidden="true">
        <div class="gridfield"></div>
        <div class="orbit orbit-one"></div>
        <div class="orbit orbit-two"></div>
        <span class="art-plus plus-one">+</span><span class="art-plus plus-two">+</span><span class="art-plus plus-three">+</span>
        <span class="art-star star-one">✦</span><span class="art-star star-two">✦</span>
        <div class="crate crate-back"><i></i><b></b><span></span></div>
        <div class="crate crate-front"><i></i><b></b><span></span></div>
        <div class="crate crate-top"><i></i><b></b><span></span></div>
        <div class="art-mark"><PackageOpen :size="31" :stroke-width="1.5" /></div>
      </div>
    </section>

    <div v-if="page === 'workbench' && activeKit && activeRun" class="workbench-wrap">
      <button class="back-link" type="button" @click="select('collection')"><ArrowLeft :size="17" /> My sandboxes</button>
      <Workbench :key="active.key" :kit="activeKit" :run="activeRun" :releasing="pending[active.key]" @release="release" />
    </div>

    <Settings v-if="page === 'settings'" :username="store.username" :cloud-saved="store.cloud_saved"
      :cloud-available="!loading && !store.target_errors.cloud" :mutate="changeSettings" />

    <section v-if="page === 'catalog' || page === 'collection'" id="kits" class="catalog">
      <div class="section-head">
        <div>
          <h2>{{ page === 'catalog' ? 'Sandbox kits' : 'My sandboxes' }}</h2>
          <p v-if="page === 'collection'">Launch a kit on your machine or in Docker’s cloud.</p>
        </div>
        <span v-if="!loading" class="kit-count">{{ displayedKits.length }} {{ displayedKits.length === 1 ? 'kit' : 'kits' }}</span>
      </div>
      <div v-if="loading" class="empty"><LoaderCircle class="spin" :size="23" /> Loading kits…</div>
      <div v-else-if="page === 'collection' && !displayedKits.length" class="empty">
        <PackageOpen :size="34" />
        <h3>Your collection is empty</h3>
        <button class="primary" type="button" @click="select('catalog')">Browse kits <ArrowRight :size="17" /></button>
      </div>
      <div v-else class="kit-grid">
        <article class="card" v-for="kit in displayedKits" :key="kit.id">
          <div class="card-top">
            <KitIcon :kit-id="kit.id" />
            <div class="owned" v-if="store.owned[kit.id]"><BadgeCheck :size="15" /> Owned</div>
            <div class="price" v-else :title="`${coins.format(kit.price)} Whale Coins`"><CircleDollarSign :size="16" /> {{ coins.format(kit.price) }}</div>
          </div>
          <p class="kit-label">{{ kit.label }}</p>
          <h3>{{ kit.name }}</h3>
          <p class="kit-description">{{ kit.description }}</p>
          <div class="card-actions">
            <button v-if="!store.owned[kit.id]" type="button" class="buy" :disabled="pending[kit.id]" @click="purchase(kit)">
              {{ pending[kit.id] ? 'Buying…' : 'Buy kit' }} <component :is="pending[kit.id] ? LoaderCircle : ArrowUpRight" :class="{ spin: pending[kit.id] }" :size="17" />
            </button>
            <template v-else>
              <div class="launch-buttons">
                <button v-for="target in targets" :key="target.id" type="button" :class="target.id === 'cloud' ? 'primary' : 'secondary'"
                  :disabled="pending[runKey(kit, target.id)] || !!store.target_errors[target.id]"
                  @click="launch(kit, target.id)">
                  <component :is="pending[runKey(kit, target.id)] ? LoaderCircle : target.icon" :size="17" :class="{ spin: pending[runKey(kit, target.id)] }" />
                  <span>{{ pending[runKey(kit, target.id)] ? 'Starting…' : (runFor(kit, target.id) ? 'Open ' : 'Run ') + target.name }}<small v-if="!pending[runKey(kit, target.id)] && !runFor(kit, target.id)">{{ kit[target.id] }} Whale Coins</small></span>
                </button>
              </div>
              <small v-if="store.target_errors.local" class="target-note">{{ store.target_errors.local }}</small>
              <small v-if="store.target_errors.cloud" class="target-note">
                Cloud unavailable. <button class="text-button" type="button" @click="select('settings')">Configure Cloud credentials</button>
              </small>
            </template>
          </div>
        </article>
      </div>
    </section>

    <footer class="footer"><span><Box :size="15" /> Powered by the Docker Sandboxes Go SDK</span></footer>
  </main>
</template>
