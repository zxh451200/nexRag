import { lazy } from 'react'
import type { ModuleRoute } from '@/framework/router/types'

export const routes: ModuleRoute[] = [
  {
    path: 'ragvoice',
    component: lazy(() => import('./RagvoicePage')),
    perm: 'ragvoice:list',
    menu: { title: 'ragvoice.menu', icon: 'FileText', order: 100, group: 'content' },
  },
]
