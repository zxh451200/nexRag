import { lazy } from 'react'
import type { ModuleRoute } from '@/framework/router/types'

export const routes: ModuleRoute[] = [
  {
    path: 'ragapi',
    component: lazy(() => import('./RagapiPage')),
    perm: 'ragapi:list',
    menu: { title: 'ragapi.menu', icon: 'FileText', order: 100, group: 'content' },
  },
]
