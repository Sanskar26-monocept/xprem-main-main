import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link, useSearchParams } from 'react-router';
import {
  AlertTriangle,
  ArrowRight,
  Check,
  CircleCheck,
  CircleDashed,
  CircleX,
  ClipboardCopy,
  Copy,
  Info,
  Lock,
  RefreshCw,
  Search,
} from 'lucide-react';
import clsx from 'clsx';
import {
  api,
  ApiProblemError,
  type ServerConfig,
  type ServerConfigItem,
  type ServerHealth,
  type ServerHealthCheck,
  type ServerRecommendation,
} from '@/lib/api';
import { useSettings } from '@/lib/SettingsContext';
import { useCurrentUser } from '@/lib/CurrentUserContext';
import { formatRelativeTimestamp } from '@/lib/utils';
import { useToast } from '@/hooks/use-toast';
import { PageHeader } from '@/components/PageHeader';
import { ApiError } from '@/components/APIError';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Skeleton } from '@/components/ui/skeleton';

const OVERVIEW = 'overview';

const useCopy = () => {
  const { toast } = useToast();
  return async (text: string, what: string) => {
    try {
      await navigator.clipboard.writeText(text);
      toast({ title: `${what} copied` });
    } catch {
      toast({ title: `Could not copy ${what.toLowerCase()}`, variant: 'destructive' });
    }
  };
};

// The variable behind a setting, copyable: what an operator needs to change it.
const EnvChip = ({ env }: { env: string }) => {
  const copy = useCopy();
  return (
    <button
      type="button"
      onClick={() => copy(env, 'Variable name')}
      title="Copy variable name"
      className="group inline-flex items-center gap-1 rounded border bg-muted/50 px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground transition-colors hover:border-foreground/20 hover:text-foreground">
      {env}
      <Copy className="h-3 w-3 opacity-0 transition-opacity group-hover:opacity-100" />
    </button>
  );
};

const ItemValue = ({ item }: { item: ServerConfigItem }) => {
  const copy = useCopy();
  if (item.link) {
    return (
      <Link
        to={item.link}
        className="inline-flex items-center gap-1 text-sm font-medium text-primary hover:underline">
        {item.value}
        <ArrowRight className="h-3.5 w-3.5" />
      </Link>
    );
  }
  if (item.kind === 'secret') {
    const set = item.value === 'Configured';
    return (
      <span
        className={clsx(
          'inline-flex items-center gap-1.5 text-sm',
          set ? 'text-foreground' : 'text-muted-foreground'
        )}>
        <Lock className="h-3.5 w-3.5" strokeWidth={1.75} />
        {item.value}
      </span>
    );
  }
  if (item.kind === 'toggle') {
    const on = item.value === 'On';
    return (
      <span className="inline-flex items-center gap-2 text-sm">
        <span
          className={clsx('h-2 w-2 rounded-full', on ? 'bg-emerald-500' : 'bg-muted-foreground/30')}
        />
        {item.value}
      </span>
    );
  }
  if (item.kind === 'url') {
    return (
      <button
        type="button"
        onClick={() => copy(item.value, item.label)}
        title="Copy"
        className="group inline-flex max-w-full items-center gap-1.5 break-all text-left font-mono text-xs hover:text-primary">
        {item.value}
        <Copy className="h-3 w-3 shrink-0 opacity-50 group-hover:opacity-100" />
      </button>
    );
  }
  const missing = item.value === 'Not set';
  return (
    <span
      className={clsx(
        'break-all text-sm',
        missing ? 'text-muted-foreground' : 'font-medium text-foreground'
      )}>
      {item.value}
    </span>
  );
};

const ItemRow = ({ item, context }: { item: ServerConfigItem; context?: string }) => (
  <div className="grid gap-x-6 gap-y-2 px-5 py-4 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
    <div className="min-w-0">
      {context && <p className="mb-0.5 text-xs text-muted-foreground/80">{context}</p>}
      <p className="text-sm font-medium">{item.label}</p>
      {item.hint && (
        <p className="mt-1 text-xs leading-relaxed text-muted-foreground">{item.hint}</p>
      )}
    </div>
    <div className="flex min-w-0 flex-col items-start gap-1.5 sm:items-end sm:text-right">
      <ItemValue item={item} />
      {(item.env || item.isDefault) && (
        <div className="flex flex-wrap items-center gap-1.5 sm:justify-end">
          {item.isDefault && item.kind !== 'secret' && (
            <span className="rounded-full bg-muted px-1.5 py-px text-[10px] font-medium uppercase tracking-wide text-muted-foreground">
              Default
            </span>
          )}
          {item.env && <EnvChip env={item.env} />}
        </div>
      )}
    </div>
  </div>
);

const Card = ({ title, children }: { title?: string; children: React.ReactNode }) => (
  <section className="overflow-hidden rounded-xl border bg-card shadow-card">
    {title && (
      <h3 className="border-b bg-muted/40 px-5 py-3 text-sm font-medium text-foreground">
        {title}
      </h3>
    )}
    <div className="divide-y">{children}</div>
  </section>
);

const HEALTH_STATUS = {
  ok: { icon: CircleCheck, className: 'text-emerald-600 dark:text-emerald-400', label: 'Healthy' },
  failing: { icon: CircleX, className: 'text-red-600 dark:text-red-400', label: 'Failing' },
  not_configured: {
    icon: CircleDashed,
    className: 'text-muted-foreground',
    label: 'Not used',
  },
} as const;

const HealthRow = ({ check }: { check: ServerHealthCheck }) => {
  const status = HEALTH_STATUS[check.status];
  return (
    <div className="flex items-start gap-3 px-5 py-3.5">
      <status.icon className={clsx('mt-0.5 h-4 w-4 shrink-0', status.className)} />
      <div className="min-w-0 flex-1">
        <div className="flex items-baseline justify-between gap-3">
          <p className="text-sm font-medium">{check.label}</p>
          <span className={clsx('shrink-0 text-xs', status.className)}>
            {status.label}
            {check.status !== 'not_configured' && (
              <span className="text-muted-foreground"> · {check.latencyMs} ms</span>
            )}
          </span>
        </div>
        <p
          className={clsx(
            'mt-0.5 break-words text-xs',
            check.status === 'failing' ? 'text-red-600 dark:text-red-400' : 'text-muted-foreground'
          )}>
          {check.detail}
        </p>
      </div>
    </div>
  );
};

const HealthCard = ({
  health,
  loading,
  error,
  refreshing,
  onRefresh,
}: {
  health?: ServerHealth;
  loading: boolean;
  error: Error | null;
  refreshing: boolean;
  onRefresh: () => void;
}) => (
  <section className="overflow-hidden rounded-xl border bg-card shadow-card">
    <div className="flex items-center justify-between gap-3 border-b bg-muted/40 px-5 py-2.5">
      <div>
        <h3 className="text-sm font-medium">Health</h3>
        {health && (
          <p className="text-xs text-muted-foreground">
            Checked {formatRelativeTimestamp(health.checkedAt)}
          </p>
        )}
      </div>
      <Button variant="ghost" size="sm" onClick={onRefresh} disabled={refreshing}>
        <RefreshCw className={clsx('h-3.5 w-3.5', refreshing && 'animate-spin')} />
        Check again
      </Button>
    </div>
    {loading ? (
      <div className="space-y-3 p-5">
        {[0, 1, 2, 3].map(i => (
          <Skeleton key={i} className="h-9" />
        ))}
      </div>
    ) : error ? (
      <p className="px-5 py-4 text-sm text-red-600 dark:text-red-400">
        The health check did not answer: {error.message}
      </p>
    ) : (
      <div className="divide-y">
        {health?.checks.map(check => <HealthRow key={check.id} check={check} />)}
      </div>
    )}
  </section>
);

const RecommendationRow = ({
  rec,
  sectionTitle,
  onOpenSection,
}: {
  rec: ServerRecommendation;
  sectionTitle?: string;
  onOpenSection: () => void;
}) => {
  const warning = rec.severity === 'warning';
  const Icon = warning ? AlertTriangle : Info;
  return (
    <div className="flex gap-3 px-5 py-4">
      <Icon
        className={clsx(
          'mt-0.5 h-4 w-4 shrink-0',
          warning ? 'text-amber-600 dark:text-amber-400' : 'text-sky-600 dark:text-sky-400'
        )}
      />
      <div className="min-w-0 flex-1">
        <p className="text-sm font-medium">{rec.title}</p>
        <p className="mt-1 text-sm leading-relaxed text-muted-foreground">{rec.detail}</p>
        <div className="mt-2 flex flex-wrap items-center gap-1.5">
          {rec.env?.map(env => <EnvChip key={env} env={env} />)}
          {sectionTitle && (
            <button
              type="button"
              onClick={onOpenSection}
              className="ml-1 inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline">
              {sectionTitle} settings
              <ArrowRight className="h-3 w-3" />
            </button>
          )}
        </div>
      </div>
    </div>
  );
};

const Summary = ({ config }: { config: ServerConfig }) => {
  const copy = useCopy();
  const tiles = [
    { label: 'Version', value: config.version },
    { label: 'Mode', value: config.mode === 'control-plane' ? 'Control plane' : 'Stateless' },
  ];
  return (
    <div className="grid gap-3 sm:grid-cols-[auto_auto_minmax(0,1fr)]">
      {tiles.map(tile => (
        <div key={tile.label} className="rounded-xl border bg-card px-5 py-4 shadow-card">
          <p className="text-xs text-muted-foreground">{tile.label}</p>
          <p className="mt-1 whitespace-nowrap font-medium">{tile.value}</p>
        </div>
      ))}
      <div className="min-w-0 rounded-xl border bg-card px-5 py-4 shadow-card">
        <p className="text-xs text-muted-foreground">Base URL</p>
        <button
          type="button"
          onClick={() => copy(config.baseUrl, 'Base URL')}
          title="Copy"
          className="group mt-1 flex max-w-full items-center gap-1.5 font-mono text-sm hover:text-primary">
          <span className="truncate">{config.baseUrl}</span>
          <Copy className="h-3.5 w-3.5 shrink-0 opacity-50 group-hover:opacity-100" />
        </button>
      </div>
    </div>
  );
};

// A redacted snapshot to paste into a support request: every setting as the
// page shows it (secrets already reduced to set/not set by the server), the
// open recommendations and the last health check.
const diagnosticsText = (config: ServerConfig, health?: ServerHealth) =>
  JSON.stringify(
    {
      version: config.version,
      mode: config.mode,
      baseUrl: config.baseUrl,
      generatedAt: config.generatedAt,
      settings: Object.fromEntries(
        config.sections.flatMap(section =>
          section.groups.flatMap(group =>
            group.items.map(item => [
              item.env ?? `${section.id}.${item.label}`,
              item.isDefault ? `${item.value} (default)` : item.value,
            ])
          )
        )
      ),
      recommendations: config.recommendations.map(rec => rec.id),
      health: health?.checks.map(({ id, status, latencyMs, detail }) => ({
        id,
        status,
        latencyMs,
        detail,
      })),
    },
    null,
    2
  );

const matches = (item: ServerConfigItem, query: string) =>
  [item.label, item.env, item.hint, item.kind === 'secret' ? '' : item.value]
    .filter(Boolean)
    .some(text => text!.toLowerCase().includes(query));

// A server older than this page has no /api/settings/server: the route is
// missing rather than failing. Seen from another origin (the Vite dev server
// against a remote backend), that server's 404 carries no CORS headers, so the
// browser reports a network error instead. The dashboard already loaded the
// rest of its settings from this same server, so a network error on this one
// call means the route, not the server, is missing.
const isMissingEndpoint = (error: Error) =>
  (error instanceof ApiProblemError && (error.status === 404 || error.status === 405)) ||
  /Status: 40[45]$/.test(error.message) ||
  error instanceof TypeError;

const BasicView = ({ note }: { note: string }) => {
  const { SERVER_VERSION, CONTROL_PLANE_ENABLED } = useSettings();
  return (
    <div className="w-full">
      <PageHeader title="Settings" description="How this server is set up." />
      <div className="space-y-4">
        <Card>
          <ItemRow
            item={{ label: 'Version', value: SERVER_VERSION, kind: 'text', isDefault: false }}
          />
          <ItemRow
            item={{
              label: 'Mode',
              value: CONTROL_PLANE_ENABLED ? 'Control plane' : 'Stateless',
              kind: 'text',
              isDefault: false,
            }}
          />
        </Card>
        <div className="flex items-center gap-2.5 rounded-xl border border-dashed bg-muted/30 px-4 py-3 text-xs text-muted-foreground">
          <Lock className="h-3.5 w-3.5 shrink-0" strokeWidth={1.75} />
          {note}
        </div>
      </div>
    </div>
  );
};

export const Settings = () => {
  const { isAdmin } = useCurrentUser();
  return isAdmin ? (
    <AdminSettings />
  ) : (
    <BasicView note="The full server configuration and health checks are visible to admins only." />
  );
};

const AdminSettings = () => {
  const copy = useCopy();
  const [searchParams, setSearchParams] = useSearchParams();
  const [query, setQuery] = useState('');
  const [copied, setCopied] = useState(false);

  const configQuery = useQuery({
    queryKey: ['server-config'],
    queryFn: () => api.getServerConfig(),
    // A missing route will not appear on retry; show the fallback at once.
    retry: (failureCount, error) => !isMissingEndpoint(error) && failureCount < 3,
  });
  const healthQuery = useQuery({
    queryKey: ['server-health'],
    queryFn: () => api.getServerHealth(),
    refetchOnWindowFocus: false,
  });

  const config = configQuery.data;
  const sections = useMemo(() => config?.sections ?? [], [config]);
  const requestedTab = searchParams.get('tab') ?? OVERVIEW;
  const tab = sections.some(section => section.id === requestedTab) ? requestedTab : OVERVIEW;
  const setTab = (next: string) =>
    setSearchParams(
      current => {
        const params = new URLSearchParams(current);
        if (next === OVERVIEW) params.delete('tab');
        else params.set('tab', next);
        return params;
      },
      { replace: true }
    );

  const trimmedQuery = query.trim().toLowerCase();
  const searchResults = useMemo(
    () =>
      trimmedQuery
        ? sections.flatMap(section =>
            section.groups.flatMap(group =>
              group.items
                .filter(item => matches(item, trimmedQuery))
                .map(item => ({ item, context: `${section.title} · ${group.title}` }))
            )
          )
        : [],
    [sections, trimmedQuery]
  );

  const failingChecks = healthQuery.data?.checks.filter(c => c.status === 'failing').length ?? 0;
  const warnings = config?.recommendations.filter(r => r.severity === 'warning').length ?? 0;
  const sectionTitle = (id: string) => sections.find(section => section.id === id)?.title;
  const activeSection = sections.find(section => section.id === tab);

  const copyDiagnostics = async () => {
    if (!config) return;
    await copy(diagnosticsText(config, healthQuery.data), 'Diagnostics');
    setCopied(true);
    window.setTimeout(() => setCopied(false), 2000);
  };

  if (configQuery.isError && isMissingEndpoint(configQuery.error)) {
    return (
      <BasicView note="This server is older than the dashboard: update it to see its full configuration, health checks and recommendations." />
    );
  }

  return (
    <div className="w-full">
      <PageHeader
        title="Settings"
        description="How this server is configured, whether its services are healthy, and what to improve. Settings come from the server's environment variables, so they are changed in your deployment and take effect on restart."
        actions={
          <Button variant="outline" size="sm" onClick={copyDiagnostics} disabled={!config}>
            {copied ? <Check className="h-4 w-4" /> : <ClipboardCopy className="h-4 w-4" />}
            Copy diagnostics
          </Button>
        }
      />

      {configQuery.isError ? (
        <ApiError error={configQuery.error} />
      ) : !config ? (
        <div className="space-y-4">
          <Skeleton className="h-10 w-full max-w-xl" />
          <Skeleton className="h-24" />
          <Skeleton className="h-72" />
        </div>
      ) : (
        <>
          <div className="mb-6 flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
            <div
              role="tablist"
              aria-label="Settings sections"
              className="flex gap-1 overflow-x-auto rounded-lg border bg-muted/40 p-1">
              {[{ id: OVERVIEW, title: 'Overview' }, ...sections].map(section => {
                const selected = !trimmedQuery && tab === section.id;
                const alerts =
                  section.id === OVERVIEW
                    ? warnings + failingChecks
                    : config.recommendations.filter(
                        r => r.section === section.id && r.severity === 'warning'
                      ).length;
                return (
                  <button
                    key={section.id}
                    type="button"
                    role="tab"
                    aria-selected={selected}
                    onClick={() => {
                      setQuery('');
                      setTab(section.id);
                    }}
                    className={clsx(
                      'flex h-8 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-md px-3 text-sm transition',
                      selected
                        ? 'bg-card font-medium text-foreground shadow-card'
                        : 'text-muted-foreground hover:text-foreground'
                    )}>
                    {section.title}
                    {alerts > 0 && (
                      <span className="rounded-full bg-amber-500/15 px-1.5 text-[11px] font-medium text-amber-700 dark:text-amber-300">
                        {alerts}
                      </span>
                    )}
                  </button>
                );
              })}
            </div>
            <div className="relative w-full lg:w-72">
              <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={query}
                onChange={event => setQuery(event.target.value)}
                placeholder="Search settings or variables"
                aria-label="Search settings"
                className="pl-9"
              />
            </div>
          </div>

          {trimmedQuery ? (
            searchResults.length > 0 ? (
              <Card
                title={`${searchResults.length} matching setting${searchResults.length === 1 ? '' : 's'}`}>
                {searchResults.map(({ item, context }) => (
                  <ItemRow key={`${context}-${item.label}`} item={item} context={context} />
                ))}
              </Card>
            ) : (
              <div className="rounded-xl border border-dashed p-10 text-center text-sm text-muted-foreground">
                No setting matches “{query.trim()}”.
              </div>
            )
          ) : tab === OVERVIEW ? (
            <div className="space-y-6">
              <Summary config={config} />
              <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]">
                <HealthCard
                  health={healthQuery.data}
                  loading={healthQuery.isLoading}
                  error={healthQuery.error}
                  refreshing={healthQuery.isFetching}
                  onRefresh={() => healthQuery.refetch()}
                />
                <section className="overflow-hidden rounded-xl border bg-card shadow-card">
                  <div className="border-b bg-muted/40 px-5 py-3">
                    <h3 className="text-sm font-medium">Recommendations</h3>
                  </div>
                  {config.recommendations.length === 0 ? (
                    <div className="flex items-center gap-2.5 px-5 py-6 text-sm text-muted-foreground">
                      <CircleCheck className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
                      Nothing to improve. This server follows every recommended practice we check.
                    </div>
                  ) : (
                    <div className="divide-y">
                      {config.recommendations.map(rec => (
                        <RecommendationRow
                          key={rec.id}
                          rec={rec}
                          sectionTitle={sectionTitle(rec.section)}
                          onOpenSection={() => setTab(rec.section)}
                        />
                      ))}
                    </div>
                  )}
                </section>
              </div>
            </div>
          ) : activeSection ? (
            <div className="space-y-6">
              <p className="text-sm text-muted-foreground">{activeSection.description}</p>
              {config.recommendations
                .filter(rec => rec.section === activeSection.id)
                .map(rec => (
                  <div
                    key={rec.id}
                    className={clsx(
                      'flex gap-3 rounded-xl border px-4 py-3 text-sm',
                      rec.severity === 'warning'
                        ? 'border-amber-500/30 bg-amber-500/5'
                        : 'border-sky-500/30 bg-sky-500/5'
                    )}>
                    {rec.severity === 'warning' ? (
                      <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
                    ) : (
                      <Info className="mt-0.5 h-4 w-4 shrink-0 text-sky-600 dark:text-sky-400" />
                    )}
                    <div>
                      <p className="font-medium">{rec.title}</p>
                      <p className="mt-0.5 text-muted-foreground">{rec.detail}</p>
                    </div>
                  </div>
                ))}
              {activeSection.groups.map(group => (
                <Card key={group.title} title={group.title}>
                  {group.items.map(item => (
                    <ItemRow key={`${item.env ?? ''}-${item.label}`} item={item} />
                  ))}
                </Card>
              ))}
            </div>
          ) : null}
        </>
      )}
    </div>
  );
};
