/// <reference types="vite/client" />

import 'vue-router'

declare module 'vue-router' {
  interface RouteMeta {
    audience?: 'staff'
    portal?: 'customer' | 'employee'
    title?: string
    /** Site-wide administration pages; only `me.site_admin` may open them. */
    requiresSiteAdmin?: boolean
  }
}

declare module '*.vue' {
  import type { DefineComponent } from 'vue'
  const component: DefineComponent<object, object, unknown>
  export default component
}
