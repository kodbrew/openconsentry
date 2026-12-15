import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { Tooltip } from 'radix-ui'
import { Toaster } from 'sonner'
import { I18nProvider } from './i18n'
import { router } from './router'
import { ApiError } from './lib/api'
import './index.css'

function applyTheme() {
  let pref = 'system'
  try {
    pref = localStorage.getItem('oc.theme') ?? 'system'
  } catch {
    /* ignore */
  }
  const dark = pref === 'dark' || (pref === 'system' && matchMedia('(prefers-color-scheme: dark)').matches)
  document.documentElement.classList.toggle('dark', dark)
}
applyTheme()
matchMedia('(prefers-color-scheme: dark)').addEventListener('change', applyTheme)

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: (n, e) => !(e instanceof ApiError && e.status < 500) && n < 2,
      refetchOnWindowFocus: false,
    },
  },
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <I18nProvider>
        <Tooltip.Provider>
          <RouterProvider router={router} />
          <Toaster position="bottom-right" toastOptions={{ className: 'font-sans text-[13px]' }} />
        </Tooltip.Provider>
      </I18nProvider>
    </QueryClientProvider>
  </StrictMode>,
)
