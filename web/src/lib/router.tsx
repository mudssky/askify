import { createRootRoute, createRoute, createRouter, Outlet } from '@tanstack/react-router'
import { App } from '../App'

export interface RootSearchParams {
  embed?: string
  theme?: string
  lang?: string
  motion?: string
  os?: string
  folder?: string
}

function pickString(raw: unknown): string | undefined {
  if (typeof raw === 'string' && raw.trim() !== '') {
    return raw.trim()
  }
  if (typeof raw === 'number' || typeof raw === 'boolean') {
    return String(raw)
  }
  return undefined
}

const rootRoute = createRootRoute({
  validateSearch: (search: Record<string, unknown>): RootSearchParams => ({
    embed: pickString(search.embed),
    theme: pickString(search.theme),
    lang: pickString(search.lang),
    motion: pickString(search.motion),
    os: pickString(search.os),
    folder: pickString(search.folder),
  }),
  component: () => (
    <>
      <App />
      <Outlet />
    </>
  ),
})

const emptyRouteView = () => null

const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/',
  component: emptyRouteView,
})

const askDetailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/asks/$itemId',
  component: emptyRouteView,
})

const artifactsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/artifacts',
  component: emptyRouteView,
})

const artifactDetailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/artifacts/$artifactId',
  component: emptyRouteView,
})

const workspacesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/workspaces',
  component: emptyRouteView,
})

const workspaceDetailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/workspaces/$wsId',
  component: emptyRouteView,
})

const workspaceSubRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/workspaces/$wsId/$wsSub',
  component: emptyRouteView,
})

const historyRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/history',
  component: emptyRouteView,
})

const sharesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/shares',
  component: emptyRouteView,
})

const observabilityRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/observability',
  component: emptyRouteView,
})

const settingsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/settings',
  component: emptyRouteView,
})

const profileRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/profile',
  component: emptyRouteView,
})

const catchAllRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '$',
  component: emptyRouteView,
})

const routeTree = rootRoute.addChildren([
  indexRoute,
  askDetailRoute,
  artifactsRoute,
  artifactDetailRoute,
  workspacesRoute,
  workspaceDetailRoute,
  workspaceSubRoute,
  historyRoute,
  sharesRoute,
  observabilityRoute,
  settingsRoute,
  profileRoute,
  catchAllRoute,
])

export const appRouter = createRouter({
  routeTree,
  defaultPreload: 'intent',
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof appRouter
  }
}
