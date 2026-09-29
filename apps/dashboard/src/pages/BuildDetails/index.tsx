import { useState } from 'react';
import type { ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useParams } from 'react-router';
import {
  Box,
  Check,
  ChevronRight,
  CircleCheck,
  Copy,
  Download,
  EllipsisVertical,
  ExternalLink,
  FileBox,
  GitBranch,
  Hexagon,
  PanelRightOpen,
} from 'lucide-react';
import { api, ApiProblemError, BuildRecord } from '@/lib/api';
import { useSelectedApp } from '@/lib/SelectedAppContext';
import { useSettings } from '@/lib/SettingsContext';
import { gitRepositoryFor } from '@/lib/git';
import { formatTimestamp } from '@/lib/utils';
import { useToast } from '@/hooks/use-toast';
import { ApiError } from '@/components/APIError';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Skeleton } from '@/components/ui/skeleton';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';
import {
  availabilityOf,
  describeVersion,
  formatDuration,
  formatSize,
  PLATFORMS,
} from '@/pages/Builds/format';
import { ExpiryLabel, PlatformIcon } from '@/pages/Builds/components';
import { ApkContents } from './ApkContents';
import { InstallButton } from './InstallDialog';
import { ProjectFiles } from './ProjectFiles';

const shortHash = (hash: string) => hash.slice(0, 7);

const Empty = () => <span className="text-muted-foreground/60">—</span>;

const CopyButton = ({ value, label }: { value: string; label: string }) => {
  const [copied, setCopied] = useState(false);
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      className="h-7 w-7 shrink-0 rounded-full bg-muted/60 text-muted-foreground hover:text-foreground"
      title={`Copy ${label}`}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(value);
          setCopied(true);
          setTimeout(() => setCopied(false), 1500);
        } catch {
          setCopied(false);
        }
      }}>
      {copied ? (
        <Check className="h-3.5 w-3.5 text-emerald-700 dark:text-emerald-300" />
      ) : (
        <Copy className="h-3.5 w-3.5" />
      )}
      <span className="sr-only">Copy {label}</span>
    </Button>
  );
};

const Card = ({ children }: { children: ReactNode }) => (
  <section className="overflow-hidden rounded-xl border bg-card shadow-card">{children}</section>
);

// A labelled band of values under a card header, like the rows on an EAS
// build page. Scrolls sideways rather than wrapping on narrow screens.
const InfoTable = ({ columns }: { columns: [string, ReactNode][] }) => (
  <div className="overflow-x-auto border-t">
    <table className="w-full text-sm">
      <thead className="bg-muted/40 text-left text-muted-foreground">
        <tr>
          {columns.map(([label]) => (
            <th key={label} className="whitespace-nowrap px-5 py-2.5 font-normal">
              {label}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        <tr className="border-t">
          {columns.map(([label, value]) => (
            <td key={label} className="whitespace-nowrap px-5 py-3 align-middle">
              {value}
            </td>
          ))}
        </tr>
      </tbody>
    </table>
  </div>
);

const CommitValue = ({ build, gitUrl }: { build: BuildRecord; gitUrl?: string }) => {
  if (!build.commitHash) return <Empty />;
  const commitUrl = gitRepositoryFor(gitUrl)?.commitUrl(build.commitHash);
  const label = (
    <code
      className="font-mono"
      title={build.gitDirty ? 'Built with uncommitted changes' : build.commitHash}>
      {shortHash(build.commitHash)}
      {build.gitDirty && '*'}
    </code>
  );
  return (
    <span className="flex items-center gap-2">
      {commitUrl ? (
        <a href={commitUrl} target="_blank" rel="noreferrer" className="hover:underline">
          {label}
        </a>
      ) : (
        label
      )}
      <CopyButton value={build.commitHash} label="commit hash" />
    </span>
  );
};

const AvailabilityBadge = ({ build }: { build: BuildRecord }) => {
  const state = availabilityOf(build);
  if (state === 'unknown') return <Empty />;
  const styles = {
    available: 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400',
    expiring: 'bg-amber-500/10 text-amber-700 dark:text-amber-400',
    expired: 'bg-destructive/10 text-destructive',
  }[state];
  return (
    <Badge className={`border-transparent ${styles}`}>
      {state === 'expired' ? 'Expired' : state === 'expiring' ? 'Expires soon' : 'Available'}
    </Badge>
  );
};

// The ⋮ menu of the artifact card: what the Builds list's Share column does.
const ArtifactMenu = ({ build }: { build: BuildRecord }) => {
  const { toast } = useToast();
  const [open, setOpen] = useState(false);
  const expired = availabilityOf(build) === 'expired';
  const item =
    'flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-left text-sm hover:bg-accent disabled:pointer-events-none disabled:opacity-50';
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="icon" className="h-9 w-9 rounded-full bg-muted/60">
          <EllipsisVertical className="h-4 w-4" />
          <span className="sr-only">Artifact actions</span>
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-56 p-1">
        {expired && (
          <p className="px-2.5 py-2 text-xs text-muted-foreground">
            This build's link has expired.
          </p>
        )}
        <button
          type="button"
          className={item}
          disabled={expired}
          onClick={async () => {
            setOpen(false);
            try {
              await navigator.clipboard.writeText(build.shareUrl);
              toast({ title: 'Copied', description: 'Install link copied to your clipboard.' });
            } catch {
              toast({ title: 'Copy failed', description: build.shareUrl, variant: 'destructive' });
            }
          }}>
          <Copy className="h-4 w-4" /> Copy install link
        </button>
        <a
          href={expired ? undefined : build.shareUrl}
          target="_blank"
          rel="noreferrer"
          aria-disabled={expired}
          className={`${item} ${expired ? 'pointer-events-none opacity-50' : ''}`}>
          <ExternalLink className="h-4 w-4" /> Open install page
        </a>
        <a
          href={expired ? undefined : build.downloadUrl}
          rel="noreferrer"
          aria-disabled={expired}
          className={`${item} ${expired ? 'pointer-events-none opacity-50' : ''}`}>
          <Download className="h-4 w-4" /> Download APK
        </a>
      </PopoverContent>
    </Popover>
  );
};

// Every recorded fact about the build, behind the header's details button.
const DetailsSheet = ({
  build,
  open,
  onOpenChange,
}: {
  build: BuildRecord;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) => {
  const mono = (value: string) => <code className="break-all font-mono text-xs">{value}</code>;
  const rows: [string, ReactNode][] = [
    ['Build ID', mono(String(build.id))],
    ['App ID', mono(build.appId)],
    ['App name', build.appName || null],
    ['Platform', PLATFORMS[build.platform].label],
    ['Profile', build.buildProfile || null],
    ['Channel', build.channel],
    ['Runtime', build.runtimeVersion ? mono(build.runtimeVersion) : null],
    ['Version', build.appVersion || null],
    ['Version code', build.versionCode || null],
    ['Branch', build.gitBranch || null],
    [
      'Commit',
      build.commitHash
        ? mono(`${build.commitHash}${build.gitDirty ? ' (uncommitted changes)' : ''}`)
        : null,
    ],
    ['Message', build.message || null],
    ['SDK version', build.sdkVersion || null],
    ['CLI version', build.cliVersion || null],
    ['Built on', build.buildHost || null],
    ['Build time', build.buildDurationMs != null ? formatDuration(build.buildDurationMs) : null],
    ['File name', mono(build.fileName)],
    ['Size', `${formatSize(build.size)} (${build.size.toLocaleString()} bytes)`],
    ['SHA-256', build.fileSha256 ? mono(build.fileSha256) : null],
    ['Uploaded by', build.uploadedBy || null],
    ['Uploaded', formatTimestamp(build.createdAt, true)],
    ['Expires', build.expiresAt ? formatTimestamp(build.expiresAt, true) : null],
    [
      'Install link',
      <a
        href={build.shareUrl}
        target="_blank"
        rel="noreferrer"
        className="break-all text-primary hover:underline">
        {build.shareUrl}
      </a>,
    ],
  ];
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="right" className="w-full overflow-y-auto sm:max-w-xl">
        <SheetHeader>
          <SheetTitle className="flex items-center gap-3">
            <PlatformIcon platform={build.platform} className="h-5" />
            {PLATFORMS[build.platform].label} build
          </SheetTitle>
          <SheetDescription>Everything recorded about build #{build.id}.</SheetDescription>
        </SheetHeader>
        <div className="mt-6 overflow-hidden rounded-xl border">
          <table className="w-full text-sm">
            <tbody className="divide-y">
              {rows.map(([label, value]) => (
                <tr key={label}>
                  <th className="w-36 border-r bg-muted/40 px-4 py-2.5 text-left align-top font-normal text-muted-foreground">
                    {label}
                  </th>
                  <td className="px-4 py-2.5">{value ?? <Empty />}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <div className="mt-8">
          <ProjectFiles buildId={build.id} />
        </div>
      </SheetContent>
    </Sheet>
  );
};

export const BuildDetails = () => {
  const params = useParams();
  const buildId = Number(params.buildId);
  const { selectedAppId } = useSelectedApp();
  const { CONTROL_PLANE_ENABLED } = useSettings();
  const queryClient = useQueryClient();
  const [detailsOpen, setDetailsOpen] = useState(false);

  const buildQuery = useQuery({
    queryKey: ['build', selectedAppId, buildId],
    enabled: !!selectedAppId && Number.isInteger(buildId),
    queryFn: async () => {
      try {
        return await api.getBuild(buildId);
      } catch (error) {
        // A server from before the single-build route has only the list;
        // any real error (an unknown id included) resurfaces below.
        if (error instanceof ApiProblemError) throw error;
        const builds = await queryClient.fetchQuery({
          queryKey: ['builds', selectedAppId],
          queryFn: () => api.getBuilds(),
        });
        const found = builds.find(build => build.id === buildId);
        if (!found) throw error;
        return found;
      }
    },
  });
  const appDetailsQuery = useQuery({
    queryKey: ['appDetails', selectedAppId],
    queryFn: () => api.getApp(selectedAppId!),
    enabled: !!selectedAppId && CONTROL_PLANE_ENABLED,
  });

  const breadcrumb = (
    <nav className="mb-6 inline-flex items-center gap-2 rounded-full border bg-card px-4 py-2 text-sm shadow-card">
      <Link
        to="/builds"
        className="flex items-center gap-2 text-muted-foreground hover:text-foreground">
        <Box className="h-4 w-4" /> Builds
      </Link>
      <ChevronRight className="h-4 w-4 text-muted-foreground" />
      <span className="font-medium">#{Number.isInteger(buildId) ? buildId : '?'}</span>
    </nav>
  );

  if (buildQuery.isLoading) {
    return (
      <div className="w-full">
        {breadcrumb}
        <div className="space-y-6">
          <Skeleton className="h-44 w-full rounded-xl" />
          <Skeleton className="h-36 w-full rounded-xl" />
          <Skeleton className="h-72 w-full rounded-xl" />
        </div>
      </div>
    );
  }
  if (buildQuery.error || !buildQuery.data) {
    return (
      <div className="w-full">
        {breadcrumb}
        {buildQuery.error ? (
          <ApiError error={buildQuery.error} />
        ) : (
          <p className="text-sm text-muted-foreground">Build not found.</p>
        )}
      </div>
    );
  }

  const build = buildQuery.data;
  const platform = PLATFORMS[build.platform].label;

  return (
    <div className="w-full">
      {breadcrumb}

      <div className="space-y-6">
        <Card>
          <div className="flex items-start justify-between gap-4 px-5 py-4">
            <div className="flex min-w-0 items-center gap-4">
              <PlatformIcon platform={build.platform} className="h-7 shrink-0" />
              <div className="min-w-0">
                <h1 className="truncate text-lg font-semibold">{platform} build</h1>
                <p className="truncate text-sm text-muted-foreground">
                  {[build.commitHash && shortHash(build.commitHash), build.message]
                    .filter(Boolean)
                    .join(' · ') || build.fileName}
                </p>
              </div>
            </div>
            <Button
              variant="ghost"
              size="icon"
              className="h-9 w-9 shrink-0 rounded-full bg-muted/60"
              title="Build details"
              onClick={() => setDetailsOpen(true)}>
              <PanelRightOpen className="h-4 w-4" />
              <span className="sr-only">Build details</span>
            </Button>
          </div>
          <InfoTable
            columns={[
              ['Profile', build.buildProfile || <Empty />],
              [
                'Deployment',
                <div className="leading-tight">
                  <div className="font-mono text-xs">{build.runtimeVersion || '—'}</div>
                  <div className="mt-1 flex items-center gap-1">
                    <Hexagon className="h-3.5 w-3.5 text-muted-foreground" /> {build.channel}
                  </div>
                </div>,
              ],
              ['Version', build.appVersion ? describeVersion(build) : <Empty />],
              [
                'Branch',
                build.gitBranch ? (
                  <span className="flex items-center gap-1.5">
                    <GitBranch className="h-3.5 w-3.5 text-muted-foreground" />
                    {build.gitBranch}
                  </span>
                ) : (
                  <Empty />
                ),
              ],
              ['Commit', <CommitValue build={build} gitUrl={appDetailsQuery.data?.gitUrl} />],
              [
                'Uploaded by',
                build.uploadedBy ? (
                  <span className="flex items-center gap-2">
                    <span className="flex h-7 w-7 items-center justify-center rounded-full bg-muted text-xs font-semibold uppercase">
                      {build.uploadedBy.charAt(0)}
                    </span>
                    {build.uploadedBy}
                  </span>
                ) : (
                  <Empty />
                ),
              ],
            ]}
          />
        </Card>

        <Card>
          <div className="flex items-center justify-between gap-4 px-5 py-4">
            <div className="flex items-center gap-3">
              <FileBox className="h-5 w-5 text-muted-foreground" />
              <h2 className="font-semibold">Build artifact</h2>
              <Badge variant="secondary">APK</Badge>
            </div>
            <div className="flex items-center gap-2">
              <InstallButton build={build} />
              <ArtifactMenu build={build} />
            </div>
          </div>
          <InfoTable
            columns={[
              [
                'Status',
                <span className="flex items-center gap-2">
                  <CircleCheck className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
                  Uploaded
                </span>,
              ],
              ['Uploaded', formatTimestamp(build.createdAt) ?? <Empty />],
              [
                'Build time',
                build.buildDurationMs != null ? formatDuration(build.buildDurationMs) : <Empty />,
              ],
              ['Size', formatSize(build.size)],
              [
                'Expires',
                build.expiresAt ? (
                  <span className="text-muted-foreground">
                    <ExpiryLabel build={build} />
                  </span>
                ) : (
                  <Empty />
                ),
              ],
              ['Availability', <AvailabilityBadge build={build} />],
            ]}
          />
        </Card>

        <ApkContents buildId={build.id} fileName={build.fileName} />
      </div>

      <DetailsSheet build={build} open={detailsOpen} onOpenChange={setDetailsOpen} />
    </div>
  );
};
