<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../api/client';

  let genres: { id: string; name: string }[] = [];
  let error = '';
  onMount(async () => {
    try {
      const res = await api.get<{ data: { id: string; name: string }[] }>('/genres');
      genres = res.data ?? [];
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

<h1>Жанры</h1>
{#if error}<p class="err">{error}</p>{/if}
<ul class="chips">
  {#each genres as g}<li><a href={'#/music/genres/' + g.id}>{g.name}</a></li>{/each}
</ul>

<style>
  .err {
    color: var(--danger);
  }
  .chips {
    list-style: none;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .chips li {
    padding: 0.3rem 0.7rem;
    background: var(--bg-secondary);
    border-radius: 999px;
  }
</style>
