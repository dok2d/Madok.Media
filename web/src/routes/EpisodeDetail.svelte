<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';

  export let params: { id?: string } = {};
  let title = '';
  let error = '';
  onMount(async () => {
    try {
      const ep = await api.get<{ title: string }>('/episodes/' + params.id);
      title = ep.title;
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

{#if error}<p class="err">{error}</p>{/if}
<h1>{title || 'Эпизод'}</h1>
<p class="muted">Плеер видео — этап 09.</p>

<style>
  .err {
    color: var(--danger);
  }
  .muted {
    color: var(--text-secondary);
  }
</style>
