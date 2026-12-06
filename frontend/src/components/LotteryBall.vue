<script setup lang="ts">
defineProps<{
  number: string
  color: 'red' | 'blue'
}>()
</script>

<template>
  <span class="lottery-ball" :class="`lottery-ball--${color}`">{{ number }}</span>
</template>

<style scoped>
.lottery-ball {
  --ball-size: var(--lottery-ball-size, clamp(1.375rem, 11cqi, 2rem));
  display: inline-grid;
  place-items: center;
  flex: none;
  inline-size: var(--ball-size);
  block-size: var(--ball-size);
  border: 1px solid var(--ball-rim);
  border-radius: 50%;
  background:
    radial-gradient(ellipse 78% 54% at 32% 5%, var(--ball-highlight), transparent 72%),
    radial-gradient(circle at 50% 15%, var(--ball-color), var(--ball-shadow) 84%);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.19),
    0 2px 5px rgba(2, 6, 23, 0.34),
    0 0 9px var(--ball-glow);
  color: #fff;
  font-size: clamp(0.6875rem, 4.8cqi, 0.8125rem);
  font-weight: 750;
  font-variant-numeric: tabular-nums;
  line-height: 1;
  text-shadow: 0 1px 2px rgba(2, 6, 23, 0.65);
}

.lottery-ball--red {
  --ball-color: #bb2448;
  --ball-shadow: #720b31;
  --ball-highlight: rgba(255, 187, 198, 0.54);
  --ball-rim: rgba(251, 113, 133, 0.64);
  --ball-glow: rgba(244, 63, 94, 0.17);
}

.lottery-ball--blue {
  --ball-color: #175eb0;
  --ball-shadow: #142b70;
  --ball-highlight: rgba(180, 229, 255, 0.56);
  --ball-rim: rgba(96, 165, 250, 0.69);
  --ball-glow: rgba(56, 189, 248, 0.19);
}
</style>
