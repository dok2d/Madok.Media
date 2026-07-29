<script lang="ts">
  // Кнопка «убрать из Продолжить просмотр», наложенная на видеокарточку.
  // Дёргает DELETE resume (на сервере для сериала чистится весь сериал) и
  // сообщает наверх, чтобы карточка исчезла сразу.
  import { createEventDispatcher } from 'svelte';
  import { api } from '../api/client';
  import Icon from './Icon.svelte';

  export let id: string;
  const dispatch = createEventDispatcher<{ removed: void }>();

  async function onClick(e: MouseEvent) {
    e.preventDefault();
    e.stopPropagation();
    try {
      await api.del(`/users/me/resume/video/item/${id}`);
    } catch {
      // даже при сетевой ошибке снимаем локально — не задерживаем UI
    }
    dispatch('removed');
  }
</script>

<button class="rm" title="Убрать из «Продолжить просмотр»" on:click={onClick}>
  <Icon name="x" size={14} />
</button>

<style>
  .rm {
    position: absolute;
    top: 0.4rem;
    left: 0.4rem;
    width: 28px;
    height: 28px;
    padding: 0;
    border: none;
    border-radius: var(--radius-pill);
    background: var(--overlay);
    color: #fff;
    display: grid;
    place-items: center;
    opacity: 0;
    transition: opacity 0.15s ease;
    z-index: 1;
  }
  :global(.cell:hover) .rm,
  :global(.poster:hover) .rm,
  .rm:focus-visible {
    opacity: 1;
  }
</style>
