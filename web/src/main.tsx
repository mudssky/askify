import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './i18n'
import './index.css'
import { appQueryClient } from './lib/queryClient'
import { appRouter } from './lib/router'

const rootEl = document.getElementById('root')
if (rootEl) {
  createRoot(rootEl).render(
    <StrictMode>
      <QueryClientProvider client={appQueryClient}>
        <RouterProvider router={appRouter} />
      </QueryClientProvider>
    </StrictMode>,
  )
}
