<script lang="ts">
  export let params: { id?: string } = {};
</script>

<h1>Плейлист {params.id}</h1>
<p class="muted">Содержимое плейлиста — этап 11.</p>

<style>
  .muted {
    color: var(--text-secondary);
  }
</style>
