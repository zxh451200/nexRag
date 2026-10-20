import { lazy } from 'react'
import type { ModuleRoute } from '@/framework/router/types'

export const routes: ModuleRoute[] = [
  {
    path: 'ragmodel',
    component: lazy(() => import('./RagmodelPage')),
    perm: 'ragmodel:list',
    menu: { title: 'ragmodel.menu', icon: 'FileText', order: 100, group: 'content' },
  },
]
