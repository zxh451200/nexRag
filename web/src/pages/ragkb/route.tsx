import { lazy } from 'react'
import type { ModuleRoute } from '@/framework/router/types'

export const routes: ModuleRoute[] = [
  {
    path: 'ragkb',
    component: lazy(() => import('./RagkbPage')),
    perm: 'ragkb:list',
    menu: { title: 'ragkb.menu', icon: 'FileText', order: 100, group: 'content' },
  },
]
