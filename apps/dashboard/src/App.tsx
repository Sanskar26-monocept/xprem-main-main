import { Layout } from '@/containers/Layout';
import { Navigate, Route, Routes, useNavigate } from 'react-router';
import { isAuthenticated } from '@/lib/auth.ts';
import { lazy, ReactNode, Suspense, useEffect } from 'react';
import { Login } from '@/pages/Login';
import { OAuthConsent } from '@/pages/OAuthConsent';
import { Toaster } from '@/components/ui/toaster.tsx';
import { Updates } from '@/pages/Updates';
import { Settings } from '@/pages/Settings';
import { Logout } from '@/pages/Logout';
import { Channels } from '@/pages/Channels';
import { SelectedAppProvider } from '@/lib/SelectedAppContext';
import { AppInfo } from '@/pages/AppInfo';
import { ApiTokens } from '@/pages/ApiTokens';
import { Users } from '@/pages/Users';
import { Account } from '@/pages/Account';
import { License } from '@/ee/pages/License';
import { Sso } from '@/ee/pages/Sso';
import { Roles } from '@/ee/pages/Roles';
import { AuditLog } from '@/ee/pages/AuditLog';
import { SettingsProvider } from '@/lib/SettingsContext';
import { CurrentUserProvider } from '@/lib/CurrentUserContext';
import { PermissionsProvider } from '@/ee/lib/PermissionsContext';
import { RequiresApp } from '@/components/RequiresApp';
import { RouteErrorBoundary } from '@/components/RouteErrorBoundary';
import { Branches } from '@/pages/Branches';
import { Builds } from '@/pages/Builds';
import { BuildDetails } from '@/pages/BuildDetails';
import { Runtimes } from '@/pages/Runtimes';
import { UpdateDetails } from '@/pages/UpdateDetails';
import { useSettings } from '@/lib/SettingsContext';

const Observe = lazy(() =>
  import('@/ee/pages/Observe').then(module => ({ default: module.Observe }))
);

function withLayout(children: ReactNode) {
  return <Layout>{children}</Layout>;
}

// App-scoped pages have nothing to render without a visible app: RequiresApp
// swaps them for the "No app available" empty state.
function withApp(children: ReactNode) {
  return <RequiresApp>{children}</RequiresApp>;
}

const DashboardHome = () => {
  const { CONTROL_PLANE_ENABLED } = useSettings();
  // The project Overview is the home page, as on EAS. A stateless server has
  // no Observe pages, so it keeps landing on its branches.
  return <Navigate to={CONTROL_PLANE_ENABLED ? '/overview' : '/branches'} replace />;
};

// The update feed is control-plane only (a stateless server has no update
// store to feed it): deep links degrade to the branches view instead of a
// page whose query can only fail.
const RequiresControlPlane = ({ children }: { children: ReactNode }) => {
  const { CONTROL_PLANE_ENABLED } = useSettings();
  return CONTROL_PLANE_ENABLED ? <>{children}</> : <Navigate to="/branches" replace />;
};

// Observe is a set of pages behind one sub-navigation, so the same element
// serves both routes: /observe only exists to catch the bare URL and redirect
// to the default page. Control-plane only like the update feed, because every
// view reads the device registry, which is a database table.
//
// The only code-split route: it carries the world map and its basemap, which
// nothing else needs. The boundary is what makes that safe, since a deploy
// under an open tab makes the chunk 404 on the next click.
const makeObserveRoute = (page?: 'overview') =>
  withLayout(
    withApp(
      <RequiresControlPlane>
        <RouteErrorBoundary>
          <Suspense
            fallback={
              <div className="h-[70vh] animate-pulse rounded-xl border bg-primary/10 motion-reduce:animate-none" />
            }>
            <Observe page={page} />
          </Suspense>
        </RouteErrorBoundary>
      </RequiresControlPlane>
    )
  );
const observeRoute = makeObserveRoute();
// The project's home page, at the top level rather than under /observe.
const overviewRoute = makeObserveRoute('overview');

export const App = () => {
  const isLoggedIn = isAuthenticated();
  const navigate = useNavigate();

  useEffect(() => {
    if (!isLoggedIn) {
      navigate('/login');
    }
  }, [isLoggedIn, navigate]);

  return (
    <>
      <Toaster />
      <Routes>
        <Route path="/login" element={<Login />} />
        {/* Standalone like /login: the OAuth bounce lands here for any account,
            and the page handles the not-signed-in case itself (returnTo). */}
        <Route path="/oauth/consent" element={<OAuthConsent />} />
        <Route
          path="*"
          element={
            isLoggedIn ? (
              <SettingsProvider>
                <CurrentUserProvider>
                  <PermissionsProvider>
                    <SelectedAppProvider>
                      <Routes>
                        <Route path="/" element={withLayout(withApp(<DashboardHome />))} />
                        <Route path="/settings" element={withLayout(withApp(<Settings />))} />
                        <Route path="/channels" element={withLayout(withApp(<Channels />))} />
                        <Route
                          path="/channels/:channelName"
                          element={withLayout(withApp(<Channels />))}
                        />
                        <Route path="/branches" element={withLayout(withApp(<Branches />))} />
                        <Route path="/runtimes" element={withLayout(withApp(<Runtimes />))} />
                        <Route
                          path="/branches/:branchName"
                          element={withLayout(withApp(<Branches />))}
                        />
                        <Route
                          path="/branches/:branchName/runtime-versions/:runtimeVersion"
                          element={withLayout(withApp(<Branches />))}
                        />
                        <Route
                          path="/branches/:branchName/runtime-versions/:runtimeVersion/updates/:updateId"
                          element={withLayout(withApp(<UpdateDetails />))}
                        />
                        <Route
                          path="/updates"
                          element={withLayout(
                            withApp(
                              <RequiresControlPlane>
                                <Updates />
                              </RequiresControlPlane>
                            )
                          )}
                        />
                        <Route
                          path="/updates/:branchName/:runtimeVersion/:updateId"
                          element={withLayout(
                            withApp(
                              <RequiresControlPlane>
                                <UpdateDetails />
                              </RequiresControlPlane>
                            )
                          )}
                        />
                        <Route
                          path="/builds"
                          element={withLayout(
                            withApp(
                              <RequiresControlPlane>
                                <Builds />
                              </RequiresControlPlane>
                            )
                          )}
                        />
                        <Route
                          path="/builds/:buildId"
                          element={withLayout(
                            withApp(
                              <RequiresControlPlane>
                                <BuildDetails />
                              </RequiresControlPlane>
                            )
                          )}
                        />
                        <Route path="/overview" element={overviewRoute} />
                        <Route path="/observe" element={observeRoute} />
                        <Route path="/observe/:page" element={observeRoute} />
                        <Route path="/app-info" element={withLayout(withApp(<AppInfo />))} />
                        <Route path="/tokens" element={withLayout(withApp(<ApiTokens />))} />
                        <Route path="/users" element={withLayout(<Users />)} />
                        <Route path="/roles" element={withLayout(<Roles />)} />
                        <Route path="/audit-logs" element={withLayout(<AuditLog />)} />
                        <Route path="/sso" element={withLayout(<Sso />)} />
                        <Route path="/license" element={withLayout(<License />)} />
                        <Route path="/account" element={withLayout(<Account />)} />
                        <Route path="/logout" element={withLayout(<Logout />)} />
                      </Routes>
                    </SelectedAppProvider>
                  </PermissionsProvider>
                </CurrentUserProvider>
              </SettingsProvider>
            ) : null
          }
        />
      </Routes>
    </>
  );
};
