import { BrowserRouter } from 'react-router';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from '@/App.tsx';
import { ThemeProvider } from '@/lib/ThemeProvider';
import { isLandingPage, routerBasename } from '@/lib/basename.ts';
import { Landing } from '@/pages/Landing';
import './index.css';

import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      refetchOnWindowFocus: false,
    },
  },
});

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        {/* The landing page stands apart from the dashboard: no router, no
            session, nothing fetched. */}
        {isLandingPage() ? (
          <Landing />
        ) : (
          <BrowserRouter basename={routerBasename()}>
            <App />
          </BrowserRouter>
        )}
      </QueryClientProvider>
    </ThemeProvider>
  </StrictMode>
);
