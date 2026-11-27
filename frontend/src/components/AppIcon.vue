<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { IconType } from '../types'

const props = withDefaults(
  defineProps<{
    iconType: IconType
    iconValue: string
    iconColor?: string
    title: string
    size?: number
    radius?: number
  }>(),
  {
    iconColor: '#6366f1',
    size: 46,
    radius: 13,
  },
)

const imgBroken = ref(false)

watch(
  () => [props.iconType, props.iconValue],
  () => {
    imgBroken.value = false
  },
)

const isImage = computed(
  () =>
    !imgBroken.value &&
    Boolean(props.iconValue) &&
    (props.iconType === 'local' || props.iconType === 'url' || props.iconType === 'library'),
)

const fallbackChar = computed(() => {
  if (props.iconType === 'emoji' && props.iconValue) return props.iconValue
  if (props.iconType === 'letter' && props.iconValue) return props.iconValue.slice(0, 2)
  const clean = (props.title || '?').trim()
  return clean ? clean[0].toUpperCase() : '?'
})

const boxStyle = computed(() => ({
  width: `${props.size}px`,
  height: `${props.size}px`,
  borderRadius: `${props.radius}px`,
}))

const fallbackBg = computed(() => {
  const base = props.iconColor || '#6366f1'
  return {
    ...boxStyle.value,
    background: `linear-gradient(135deg, ${base}dd, ${base}88)`,
    fontSize: `${Math.round(props.size * (props.iconType === 'emoji' ? 0.52 : 0.42))}px`,
  }
})
</script>

<template>
  <div v-if="isImage" class="app-icon-img-wrap" :style="boxStyle">
    <img
      :src="iconValue"
      :alt="title"
      loading="lazy"
      decoding="async"
      @error="imgBroken = true"
    />
  </div>
  <div v-else class="app-icon-fallback" :style="fallbackBg">
    <span>{{ fallbackChar }}</span>
  </div>
</template>

<style scoped>
.app-icon-img-wrap {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: rgba(255, 255, 255, 0.08);
  border: 1px solid rgba(148, 163, 184, 0.2);
  padding: 6px;
  overflow: hidden;
  flex-shrink: 0;
}

.app-icon-img-wrap img {
  width: 100%;
  height: 100%;
  object-fit: contain;
  display: block;
}

.app-icon-fallback {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-weight: 700;
  color: #ffffff;
  letter-spacing: -0.02em;
  border: 1px solid rgba(255, 255, 255, 0.16);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.25);
  flex-shrink: 0;
  user-select: none;
}
</style>
