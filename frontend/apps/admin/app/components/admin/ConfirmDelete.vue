<script setup lang="ts">
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogCancel,
  AlertDialogAction,
} from '@/components/ui/alert-dialog'

const _props = withDefaults(
  defineProps<{
    title?: string
    description?: string
    loading?: boolean
  }>(),
  {
    title: 'Confirm delete',
    description: 'Are you sure you want to delete this record? This action cannot be undone.',
    loading: false,
  },
)

const open = defineModel<boolean>('open')

const emit = defineEmits<{ confirm: [] }>()
</script>

<template>
  <AlertDialog :open="open" @update:open="open = $event">
    <AlertDialogContent>
      <AlertDialogHeader>
        <AlertDialogTitle>{{ title }}</AlertDialogTitle>
        <AlertDialogDescription>{{ description }}</AlertDialogDescription>
      </AlertDialogHeader>
      <AlertDialogFooter>
        <AlertDialogCancel>Cancel</AlertDialogCancel>
        <AlertDialogAction :disabled="loading" @click="emit('confirm')">
          {{ loading ? 'Deleting...' : 'Confirm delete' }}
        </AlertDialogAction>
      </AlertDialogFooter>
    </AlertDialogContent>
  </AlertDialog>
</template>
