<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';

  let channels: { channel: string; count: number }[] = [];
  let error = '';
  onMount(async () => {
    try {
      channels = (await api.get<{ data: typeof channels }>('/web/channels')).data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

<h1>Web</h1>
{#if error}<p class="err">{error}</p>{/if}
{#if channels.length === 0}
  <p class="muted">Каналов нет. Положите ролики в /opt/media/video/youtube/&lt;канал&gt;/ и просканируйте.</p>
{:else}
  <ul class="grid">
    {#each channels as c (c.channel)}
      <li>
        <a href={'#/video/web/' + encodeURIComponent(c.channel)}>
          {c.channel}<br /><span class="muted">{c.count} видео</span>
        </a>
      </li>
    {/each}
  </ul>
{/if}

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
    font-size: 0.85rem;
  }
  .grid {
    list-style: none;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
    gap: 0.5rem;
  }
  .grid li {
    padding: 0.6rem;
    background: var(--bg-secondary);
    border-radius: 6px;
  }
</style>
