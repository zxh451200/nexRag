import { lazy } from 'react'
import type { ModuleRoute } from '@/framework/router/types'

export const routes: ModuleRoute[] = [
  {
    path: 'ragops',
    component: lazy(() => import('./RagopsPage')),
    perm: 'ragops:list',
    menu: { title: 'ragops.menu', icon: 'FileText', order: 100, group: 'content' },
  },
]
