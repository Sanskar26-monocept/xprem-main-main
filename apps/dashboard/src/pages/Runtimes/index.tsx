import { useMemo } from 'react';
import { useQueries, useQuery } from '@tanstack/react-query';
import { Link, useNavigate } from 'react-router';
import { Cpu, GitBranch, Split } from 'lucide-react';
import { api } from '@/lib/api';
import { useSelectedApp } from '@/lib/SelectedAppContext';
import { useSettings } from '@/lib/SettingsContext';
import { formatRelativeTimestamp, formatTimestamp } from '@/lib/utils';
import { PageHeader } from '@/components/PageHeader';
import { DataTable } from '@/components/DataTable';
import { ApiError } from '@/components/APIError';
import { Badge } from '@/components/ui/badge';

type RuntimeBranch = {
  branchName: string;
  numberOfUpdates: number;
  lastUpdatedAt: string;
  activeRollout: boolean;
};

type RuntimeRow = {
  runtimeVersion: string;
  branches: RuntimeBranch[];
  numberOfUpdates: number;
  lastUpdatedAt: string;
  createdAt: string;
  activeRollout: boolean;
};

const latest = (a: string, b: string) => (new Date(a) > new Date(b) ? a : b);
const earliest = (a: string, b: string) => (new Date(a) < new Date(b) ? a : b);

const runtimePath = (branchName: string, runtimeVersion: string) =>
  `/branches/${encodeURIComponent(branchName)}/runtime-versions/${encodeURIComponent(runtimeVersion)}`;

// Every runtime version the app has published updates for, across branches.
// The server lists runtime versions per branch, so each branch is asked and
// the answers are merged here.
export const Runtimes = () => {
  const { selectedAppId } = useSelectedApp();
  const { CONTROL_PLANE_ENABLED } = useSettings();
  const navigate = useNavigate();

  const branchesQuery = useQuery({
    queryKey: ['branches', selectedAppId],
    queryFn: () => api.getBranches(),
    enabled: !!selectedAppId,
  });
  const branchNames = useMemo(
    () => (branchesQuery.data ?? []).map(branch => branch.branchName),
    [branchesQuery.data]
  );
  // Same keys as the per-branch views, so either page warms the other's cache.
  const runtimeQueries = useQueries({
    queries: branchNames.map(branchName => ({
      queryKey: ['runtimeVersions', selectedAppId, branchName],
      queryFn: () => api.getRuntimeVersions(branchName),
      enabled: !!selectedAppId,
    })),
  });

  const loading = branchesQuery.isLoading || runtimeQueries.some(query => query.isLoading);
  const error = branchesQuery.error ?? runtimeQueries.find(query => query.error)?.error ?? null;
  // A handful of branches with a few runtime versions each: cheap enough to
  // merge on every render.
  const rows = (() => {
    const byRuntime = new Map<string, RuntimeRow>();
    runtimeQueries.forEach((query, index) => {
      for (const record of query.data ?? []) {
        const branch: RuntimeBranch = {
          branchName: branchNames[index],
          numberOfUpdates: record.numberOfUpdates,
          lastUpdatedAt: record.lastUpdatedAt,
          activeRollout: !!record.activeRollout,
        };
        const row = byRuntime.get(record.runtimeVersion);
        if (!row) {
          byRuntime.set(record.runtimeVersion, {
            runtimeVersion: record.runtimeVersion,
            branches: [branch],
            numberOfUpdates: record.numberOfUpdates,
            lastUpdatedAt: record.lastUpdatedAt,
            createdAt: record.createdAt,
            activeRollout: branch.activeRollout,
          });
          continue;
        }
        row.branches.push(branch);
        row.numberOfUpdates += record.numberOfUpdates;
        row.lastUpdatedAt = latest(row.lastUpdatedAt, record.lastUpdatedAt);
        row.createdAt = earliest(row.createdAt, record.createdAt);
        row.activeRollout ||= branch.activeRollout;
      }
    });
    return [...byRuntime.values()]
      .map(row => ({
        ...row,
        branches: row.branches.sort(
          (a, b) => new Date(b.lastUpdatedAt).getTime() - new Date(a.lastUpdatedAt).getTime()
        ),
      }))
      .sort((a, b) => new Date(b.lastUpdatedAt).getTime() - new Date(a.lastUpdatedAt).getTime());
  })();

  const openRuntime = (row: RuntimeRow) =>
    navigate(
      CONTROL_PLANE_ENABLED
        ? `/updates?runtimeVersion=${encodeURIComponent(row.runtimeVersion)}`
        : runtimePath(row.branches[0].branchName, row.runtimeVersion)
    );

  return (
    <div className="w-full">
      <PageHeader
        title="Runtimes"
        description="Runtime versions this app has published updates for, across every branch. A device only receives updates published for the runtime version its binary was built with."
      />
      {error && <ApiError error={error} />}
      <DataTable
        loading={loading}
        data={rows}
        onRowClick={openRuntime}
        emptyMessage="No runtime versions yet. Publish an update and its runtime version appears here."
        columns={[
          {
            header: 'Runtime version',
            accessorKey: 'runtimeVersion',
            cell: ({ row }: { row: { original: RuntimeRow } }) => (
              <span className="flex items-center gap-2.5">
                <Cpu className="h-4 w-4 text-muted-foreground" />
                <code className="font-mono text-sm font-medium">{row.original.runtimeVersion}</code>
                {row.original.activeRollout && (
                  <Badge
                    variant="outline"
                    className="border-emerald-400/25 bg-emerald-400/10 text-emerald-700 dark:text-emerald-300">
                    <Split className="h-3 w-3" /> Rollout
                  </Badge>
                )}
              </span>
            ),
          },
          {
            header: 'Branches',
            id: 'branches',
            cell: ({ row }: { row: { original: RuntimeRow } }) => (
              // The chips lead to one branch's view, not to the row's.
              <div className="flex flex-wrap gap-1.5" onClick={event => event.stopPropagation()}>
                {row.original.branches.map(branch => (
                  <Link
                    key={branch.branchName}
                    to={runtimePath(branch.branchName, row.original.runtimeVersion)}
                    title={`${branch.numberOfUpdates} updates on ${branch.branchName}`}
                    className="inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs text-muted-foreground hover:border-foreground/30 hover:text-foreground">
                    <GitBranch className="h-3 w-3" />
                    {branch.branchName}
                  </Link>
                ))}
              </div>
            ),
          },
          {
            header: 'Updates',
            accessorKey: 'numberOfUpdates',
            cell: ({ row }: { row: { original: RuntimeRow } }) => (
              <span className="tabular-nums">{row.original.numberOfUpdates.toLocaleString()}</span>
            ),
          },
          {
            header: 'Last update',
            accessorKey: 'lastUpdatedAt',
            cell: ({ row }: { row: { original: RuntimeRow } }) => (
              <span
                className="whitespace-nowrap text-muted-foreground"
                title={formatTimestamp(row.original.lastUpdatedAt, true) ?? undefined}>
                {formatRelativeTimestamp(row.original.lastUpdatedAt) ?? '—'}
              </span>
            ),
          },
          {
            header: 'First published',
            accessorKey: 'createdAt',
            cell: ({ row }: { row: { original: RuntimeRow } }) => (
              <span className="whitespace-nowrap text-muted-foreground">
                {formatTimestamp(row.original.createdAt) ?? '—'}
              </span>
            ),
          },
        ]}
      />
    </div>
  );
};
