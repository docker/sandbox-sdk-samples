<script setup>
import { ref, watch } from 'vue';
import { Cloud, LoaderCircle, UserRound } from '@lucide/vue';

const props = defineProps({
  username: String,
  cloudSaved: Boolean,
  cloudAvailable: Boolean,
  mutate: Function,
});
const name = ref(props.username);
const method = ref('pat');
const dockerUsername = ref('');
const secret = ref('');
const profileStatus = ref('');
const cloudStatus = ref('');
const profileError = ref('');
const cloudError = ref('');
const savingProfile = ref(false);
const savingCloud = ref(false);

watch(() => props.username, username => { name.value = username; });

async function saveProfile() {
  savingProfile.value = true;
  profileStatus.value = '';
  profileError.value = '';
  try {
    await props.mutate('/api/settings/profile', 'POST', { username: name.value });
    profileStatus.value = 'Whale username saved.';
  } catch (problem) {
    profileError.value = problem.message;
  } finally {
    savingProfile.value = false;
  }
}

async function changeCloud(remove = false) {
  savingCloud.value = true;
  cloudStatus.value = '';
  cloudError.value = '';
  try {
    await props.mutate('/api/settings/cloud', remove ? 'DELETE' : 'POST',
      remove ? undefined : {
        method: method.value,
        username: method.value === 'pat' ? dockerUsername.value : '',
        secret: secret.value,
      });
    secret.value = '';
    dockerUsername.value = '';
    cloudStatus.value = remove ? 'Saved credentials removed.' : 'Credentials verified and saved.';
  } catch (problem) {
    cloudError.value = problem.message;
  } finally {
    savingCloud.value = false;
  }
}
</script>

<template>
  <section class="settings" aria-labelledby="settings-title">
    <div class="section-head"><h2 id="settings-title">Settings</h2></div>
    <div class="settings-grid">
      <section class="settings-panel" aria-labelledby="profile-title">
        <div class="settings-panel-title">
          <span class="settings-icon"><UserRound :size="21" /></span>
          <div><h3 id="profile-title">Whale profile</h3><p>Your name at Sandbox Supply Co.</p></div>
        </div>
        <form class="settings-form" @submit.prevent="saveProfile">
          <label for="whale-name">Whale username</label>
          <input id="whale-name" v-model="name" required maxlength="40" autocomplete="off">
          <div class="settings-actions">
            <button type="submit" class="primary" :disabled="savingProfile || !name?.trim() || name.trim() === username">Save username</button>
          </div>
          <p v-if="profileStatus" class="settings-success" role="status">{{ profileStatus }}</p>
          <p v-if="profileError" class="settings-error" role="alert">{{ profileError }}</p>
        </form>
      </section>
      <section class="settings-panel" aria-labelledby="cloud-title">
        <div class="settings-panel-title">
          <span class="settings-icon"><Cloud :size="21" /></span>
          <div>
            <h3 id="cloud-title">Docker Cloud credentials</h3>
            <p v-if="cloudSaved">Using credentials saved in this store.</p>
            <p v-else-if="cloudAvailable">Using credentials from the server environment.</p>
            <p v-else>Connect your Docker account to run sandboxes in Cloud.</p>
          </div>
        </div>
        <form class="settings-form" @submit.prevent="changeCloud()">
          <label for="auth-method">Authentication method</label>
          <select id="auth-method" v-model="method" @change="secret = ''">
            <option value="pat">Docker username and personal access token</option>
            <option value="token">Docker API bearer token</option>
          </select>
          <template v-if="method === 'pat'">
            <label for="docker-username">Docker username</label>
            <input id="docker-username" v-model="dockerUsername" required autocomplete="off" autocapitalize="off" spellcheck="false">
          </template>
          <label for="docker-token">{{ method === 'pat' ? 'Personal access token' : 'Docker API bearer token' }}</label>
          <input id="docker-token" v-model="secret" type="password" required autocomplete="off" autocapitalize="off" spellcheck="false">
          <div class="settings-actions">
            <button type="submit" class="primary" :disabled="savingCloud">
              <LoaderCircle v-if="savingCloud" class="spin" :size="16" /> {{ savingCloud ? 'Working…' : 'Verify and save' }}
            </button>
            <button v-if="cloudSaved" type="button" class="secondary" :disabled="savingCloud" @click="changeCloud(true)">Remove saved credentials</button>
          </div>
          <p v-if="cloudStatus" class="settings-success" role="status">{{ cloudStatus }}</p>
          <p v-if="cloudError" class="settings-error" role="alert">{{ cloudError }}</p>
        </form>
      </section>
    </div>
  </section>
</template>
