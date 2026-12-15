<script setup lang="ts">
defineProps<{
  error?: Error
  errorClass?: HTMLAttrClass
}>()
</script>

<template>
  <div class="p-2 border-red-500 border-solid border-1 rounded-1 bg-red-200" :class="errorClass">
    <div>Something went wrong</div>
    <div>Error type: {{ error?.name }}</div>
    <div>Error message: {{ error?.message }}</div>
  </div>
</template>
