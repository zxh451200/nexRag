import { lazy } from 'react'
import type { ModuleRoute } from '@/framework/router/types'

export const routes: ModuleRoute[] = [
  {
    path: 'ragdoc',
    component: lazy(() => import('./RagdocPage')),
    perm: 'ragdoc:list',
    menu: { title: 'ragdoc.menu', icon: 'FileText', order: 100, group: 'content' },
  },
]
