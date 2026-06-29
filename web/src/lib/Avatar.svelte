<script lang="ts">
  import { avatarVersion } from '../stores/auth';

  export let userId: string;
  export let username = '';
  export let hasAvatar = false;
  export let size = 32;

  // Initials: first letters of up to two words, uppercased.
  $: initials = username
    .split(/[\s._-]+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => w[0]?.toUpperCase() ?? '')
    .join('');

  // Deterministic colour from the username so each user has a stable hue.
  $: hue =
    Array.from(username).reduce((a, c) => (a * 31 + c.charCodeAt(0)) % 360, 7) || 210;

  let failed = false;
  $: src = `/api/v1/users/${userId}/avatar?v=${$avatarVersion}`;
</script>

{#if hasAvatar && !failed}
  <img
    class="avatar"
    {src}
    alt={username}
    style={`width:${size}px;height:${size}px`}
    on:error={() => (failed = true)}
  />
{:else}
  <span
    class="avatar initials"
    style={`width:${size}px;height:${size}px;font-size:${size * 0.42}px;background:hsl(${hue} 55% 45%)`}
    aria-label={username}>{initials || '?'}</span
  >
{/if}

<style>
  .avatar {
    border-radius: 50%;
    object-fit: cover;
    display: inline-block;
    vertical-align: middle;
    flex: 0 0 auto;
  }
  .initials {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: #fff;
    font-weight: 600;
    line-height: 1;
    user-select: none;
  }
</style>
