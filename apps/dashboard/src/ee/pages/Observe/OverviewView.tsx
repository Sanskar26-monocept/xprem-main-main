// Copyright (c) 2026 Axel Marciano (Mercure Technologies). All rights reserved.
// This file is governed by the Mercure Technologies Enterprise Edition License
// (see ee/LICENSE); it is NOT covered by the MIT license of this repository.

import { lazy, Suspense } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Activity,
  Box,
  Cpu,
  GitBranch,
  MousePointerClick,
  MapPin,
  Radio,
  ServerCrash,
  Smartphone,
} from 'lucide-react';
import { api } from '@/lib/api';
import { useAppPermission } from '@/ee/lib/PermissionsContext';
import { Skeleton } from '@/components/ui/skeleton';
import { liveInterval, type ObserveFilters } from './filters';
import { ObserveNotice } from './ObserveNotice';
import { TelemetryUnavailable } from './TelemetryUnavailable';

const WorldActivityMap = lazy(() =>
  import('./WorldActivityMap').then(module => ({ default: module.WorldActivityMap }))
);

const compact = new Intl.NumberFormat(undefined, { notation: 'compact', maximumFractionDigits: 1 });
const exact = new Intl.NumberFormat();

const StatTile = ({
  icon: Icon,
  label,
  value,
  hint,
}: {
  icon: typeof Activity;
  label: string;
  // null when the figure could not be read. Rendered as "n/a", never as 0: a
  // zero here reads as a measurement, and "no devices online" is a very
  // different statement from "we could not ask".
  value: number | null;
  hint: string;
}) => (
  <div
    className="rounded-xl border bg-card p-4 shadow-card"
    title={
      value == null
        ? `${label.toLowerCase()} unavailable`
        : `${exact.format(value)} ${label.toLowerCase()}`
    }>
    <div className="flex items-center gap-2 text-xs text-muted-foreground">
      <Icon className="h-3.5 w-3.5 text-primary" />
      {label}
    </div>
    <div className="mt-2 font-mono text-2xl font-semibold tabular-nums">
      {value == null ? 'n/a' : compact.format(value)}
    </div>
    <p className="mt-1 text-[11px] leading-snug text-muted-foreground">{hint}</p>
  </div>
);

export const OverviewView = ({ filters }: { filters: ObserveFilters }) => {
  const overviewQuery = useQuery({
    queryKey: ['observe', 'overview', api.getAppId(), filters.query],
    queryFn: () => api.getObserveOverview(filters.query),
    refetchInterval: liveInterval(filters.live, filters.periodSpec),
    placeholderData: previous => previous,
  });
  const overview = overviewQuery.data;
  // Live presence comes from the Postgres registry, not from telemetry: every
  // manifest poll bumps last_seen too, so this number is right even on a fleet
  // with no expo-observe. Refreshed on its own short cadence, since a 20 minute
  // window only means something if it moves. It narrows on the filters the
  // registry can honor, which is a subset of the ones this page offers: the
  // hint says so when the rest are in play, rather than letting the tile read
  // as if it answered the same question as its neighbours.
  //
  // This one tile reads the device registry rather than telemetry, so it
  // answers to identity:read while the rest of the page answers to
  // observe:read. An account may hold one and not the other, and firing the
  // request anyway would 403 on a timer and report it as "the registry did
  // not answer", which blames an outage for a permission decision.
  const canBrowseDevices = useAppPermission('identity:read', 'any-member');
  const onlineQuery = useQuery({
    queryKey: ['identity', 'online', api.getAppId(), filters.registryQuery],
    queryFn: () => api.getOnlineDevices(filters.registryQuery),
    refetchInterval: filters.live ? 30_000 : false,
    placeholderData: previous => previous,
    enabled: canBrowseDevices,
  });
  // Without a telemetry store the fleet tiles come from the same registry as
  // the presence tile: devices seen over the period and what they ran. Only
  // asked for once the overview has said telemetry is off.
  const telemetryOff = overview?.available === false;
  const summaryQuery = useQuery({
    queryKey: ['identity', 'summary', api.getAppId(), filters.registryQuery, filters.query.from],
    queryFn: () => api.getDeviceSummary(filters.registryQuery, filters.query.from),
    refetchInterval: liveInterval(filters.live, filters.periodSpec),
    placeholderData: previous => previous,
    enabled: canBrowseDevices && telemetryOff,
  });

  const onlineTile = (
    <StatTile
      icon={Radio}
      label="Online now"
      value={onlineQuery.isError || !canBrowseDevices ? null : (onlineQuery.data?.online ?? 0)}
      hint={
        !canBrowseDevices
          ? 'Counting live devices reads the device registry, which you do not have permission to browse.'
          : onlineQuery.isError
            ? 'The device registry did not answer, so this count is unknown.'
            : filters.registryHonorsAll
              ? `Pinged in the last ${onlineQuery.data?.windowMinutes ?? 20} minutes, any route`
              : `Pinged in the last ${onlineQuery.data?.windowMinutes ?? 20} minutes. Build and channel filters do not narrow this one.`
      }
    />
  );

  if (overviewQuery.isLoading) {
    return (
      <div className="space-y-5">
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-7">
          {[0, 1, 2, 3, 4, 5, 6].map(tile => (
            <Skeleton key={tile} className="h-28 rounded-xl" />
          ))}
        </div>
        <Skeleton className="h-[440px] rounded-xl" />
      </div>
    );
  }

  if (overviewQuery.isError) {
    return (
      <ObserveNotice
        icon={ServerCrash}
        tone="error"
        title="Observe could not load"
        detail="Check the server and ClickHouse logs."
      />
    );
  }

  if (telemetryOff) {
    const fleet = canBrowseDevices && !summaryQuery.isError ? summaryQuery.data : undefined;
    const figure = (value: number | undefined) =>
      !canBrowseDevices || summaryQuery.isError ? null : (value ?? 0);
    const period = filters.periodSpec.label.toLowerCase();
    return (
      <div className="space-y-5">
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-5">
          {onlineTile}
          <StatTile
            icon={Smartphone}
            label="Devices"
            value={figure(fleet?.devices)}
            hint={`Installs that checked for updates, ${period}`}
          />
          <StatTile
            icon={Box}
            label="OTA updates"
            value={figure(fleet?.updates)}
            hint="Distinct updates those devices run"
          />
          <StatTile
            icon={GitBranch}
            label="App versions"
            value={figure(fleet?.appVersions)}
            hint="Store versions in the field"
          />
          <StatTile
            icon={Cpu}
            label="Runtime versions"
            value={figure(fleet?.runtimeVersions)}
            hint="Runtimes of the updates they run"
          />
        </div>
        <p className="text-xs text-muted-foreground">
          {!canBrowseDevices
            ? 'These figures read the device registry, which you do not have permission to browse.'
            : summaryQuery.isError
              ? 'The device registry did not answer, so these figures are unknown.'
              : filters.registryHonorsAll
                ? 'From the update checks every installed app makes. Sessions, events and the map need telemetry.'
                : 'From the update checks every installed app makes. Build and channel filters do not narrow these figures.'}
        </p>
        <TelemetryUnavailable />
      </div>
    );
  }

  const summary = overview?.summary;

  return (
    <div className="space-y-5">
      {summary && (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-7">
          {onlineTile}
          {/* "Devices", not "users": expo-observe identifies an install, and
              one person with two phones is two of these. */}
          <StatTile
            icon={Smartphone}
            label="Devices"
            value={summary.users}
            hint="Installs that reported in"
          />
          <StatTile
            icon={Activity}
            label="Sessions"
            value={summary.sessions}
            hint="App runs observed"
          />
          <StatTile
            icon={MousePointerClick}
            label="Events"
            value={summary.events}
            hint="Logs and exceptions"
          />
          <StatTile
            icon={Box}
            label="OTA updates"
            value={summary.updates}
            hint="Distinct updates running"
          />
          <StatTile
            icon={GitBranch}
            label="App versions"
            value={summary.releases}
            hint="Store versions in the field"
          />
          <StatTile
            icon={Smartphone}
            label="Builds"
            value={summary.builds}
            hint="Native builds in the field"
          />
        </div>
      )}

      {(overview?.locations?.length ?? 0) > 0 ? (
        <Suspense fallback={<Skeleton className="h-[440px] rounded-xl" />}>
          <WorldActivityMap locations={overview?.locations ?? []} filters={filters} />
        </Suspense>
      ) : (
        <section className="flex items-center gap-2.5 rounded-xl border border-dashed bg-card px-5 py-4 text-sm text-muted-foreground">
          <MapPin className="h-4 w-4 shrink-0" />
          No install located yet.
        </section>
      )}
    </div>
  );
};
