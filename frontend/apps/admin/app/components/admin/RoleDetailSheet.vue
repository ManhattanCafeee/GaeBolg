<script setup lang="ts">
import { Sheet, SheetContent, SheetHeader, SheetTitle, SheetDescription } from '@/components/ui/sheet'
import type { Root_role_out } from '@ws/apisdk/lib/api/globals'
import { formatDateTime } from '@ws/apisdk/utils/format'

const _props = defineProps<{
  role: Root_role_out | null
}>()

const open = defineModel<boolean>('open')

const emit = defineEmits<{ edit: [role: Root_role_out] }>()
</script>

<template>
  <Sheet :open="open" @update:open="open = $event">
    <SheetContent side="right" class="data-[side=right]:sm:max-w-md">
      <SheetHeader v-if="role">
        <SheetTitle>{{ role.name }}</SheetTitle>
        <SheetDescription>{{ role.slug }}</SheetDescription>
      </SheetHeader>

      <div v-if="role" class="flex-1 min-h-0 overflow-y-auto mt-4 space-y-4 px-4 pb-4">
        <!-- Basic identity -->
        <div class="rounded-lg border bg-muted/30 p-3 space-y-2">
          <p class="text-xs font-medium text-muted-foreground">Basic identity</p>
          <div class="flex items-center gap-4 text-sm">
            <span class="text-muted-foreground"
              >ID <span class="font-mono text-foreground">{{ role.id }}</span></span
            >
            <span class="text-muted-foreground"
              >Slug <span class="font-mono text-foreground">{{ role.slug }}</span></span
            >
          </div>
          <div class="text-sm">
            <Badge v-if="role.is_system" variant="secondary" class="text-xs">System Role</Badge>
            <span v-else class="text-muted-foreground">Custom Role</span>
          </div>
        </div>

        <!-- Description -->
        <div v-if="role.description" class="rounded-lg border p-3">
          <p class="text-xs font-medium text-muted-foreground mb-1">Description</p>
          <p class="text-sm">{{ role.description }}</p>
        </div>

        <!-- Permission list -->
        <div class="rounded-lg border p-3">
          <p class="text-xs font-medium text-muted-foreground mb-2">
            Permissions ({{ role.permissions?.length ?? 0 }})
          </p>
          <div class="flex flex-wrap gap-1">
            <Badge v-for="p in role.permissions" :key="p.slug" variant="outline" class="text-xs">
              {{ p.name }}
            </Badge>
            <span v-if="!role.permissions?.length" class="text-xs text-muted-foreground">None</span>
          </div>
        </div>

        <!-- Timestamps -->
        <div class="rounded-lg border p-3">
          <p class="text-xs font-medium text-muted-foreground mb-2">Timestamps</p>
          <div class="grid grid-cols-2 gap-x-6 gap-y-2">
            <div class="space-y-0.5">
              <p class="text-xs text-muted-foreground">Created At</p>
              <p class="text-sm">{{ formatDateTime(role.created_at) }}</p>
            </div>
            <div class="space-y-0.5">
              <p class="text-xs text-muted-foreground">Updated At</p>
              <p class="text-sm">{{ formatDateTime(role.updated_at) }}</p>
            </div>
          </div>
        </div>

        <div v-if="!role.is_system" class="pt-2">
          <Button class="w-full" @click="emit('edit', role)"> Edit Role </Button>
        </div>
      </div>
    </SheetContent>
  </Sheet>
</template>
