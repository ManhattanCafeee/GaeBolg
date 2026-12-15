import type { Component } from 'vue'
import { markRaw } from 'vue'
import { LayoutDashboard, Store, Shield, Image, Ban, Settings } from '@lucide/vue'

export interface MenuItemDef {
  id: string
  to: string
  label: string
  desc: string
  icon: Component
  perm?: string
  group: string
}

export const MENU_REGISTRY: MenuItemDef[] = [
  {
    id: 'dashboard',
    to: '/',
    label: 'Dashboard',
    desc: 'Shortcuts and welcome',
    icon: markRaw(LayoutDashboard),
    group: 'Home',
  },
  {
    id: 'store',
    to: '/store',
    label: 'Store Management',
    desc: 'Manage store info',
    icon: markRaw(Store),
    perm: 'store.view',
    group: 'System Settings',
  },
  {
    id: 'sys-user',
    to: '/sys-user',
    label: 'User Management',
    desc: 'Manage system users',
    icon: markRaw(Shield),
    perm: 'admin.view',
    group: 'System Settings',
  },
  {
    id: 'role',
    to: '/role',
    label: 'Role Management',
    desc: 'Manage roles and permissions',
    icon: markRaw(Shield),
    perm: 'role.view',
    group: 'System Settings',
  },
  {
    id: 'media',
    to: '/media',
    label: 'Media Management',
    desc: 'Upload images and videos',
    icon: markRaw(Image),
    perm: 'media.manage',
    group: 'Content Management',
  },
  {
    id: 'ip-ban',
    to: '/ip-ban',
    label: 'IP Ban',
    desc: 'Manage IP bans and unbans',
    icon: markRaw(Ban),
    perm: 'ipban.view',
    group: 'System Settings',
  },
  {
    id: 'system-config',
    to: '/system-config',
    label: 'System Configuration',
    desc: 'Manage system parameters',
    icon: markRaw(Settings),
    perm: 'admin.view',
    group: 'System Settings',
  },
]

export const DEFAULT_GROUP_ORDER = ['Home', 'Content Management', 'System Settings']
