import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router';
import { api, BuildJobRecord, BuildJobStatus } from '@/lib/api';
import { useSelectedApp } from '@/lib/SelectedAppContext';
import { formatRelativeTimestamp, formatTimestamp } from '@/lib/utils';
import { useToast } from '@/hooks/use-toast';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';

const STATUS_LABEL: Record<BuildJobStatus, string> = {
  queued: 'Queued',
  running: 'Building',
  succeeded: 'Succeeded',
  failed: 'Failed',
  canceled: 'Canceled',
};

const isActive = (job: BuildJobRecord) => job.status === 'queued' || job.status === 'running';

const StatusBadge = ({ status }: { status: BuildJobStatus }) => (
  <Badge variant={status === 'failed' ? 'destructive' : status === 'succeeded' ? 'default' : 'outline'}>
    {STATUS_LABEL[status]}
  </Badge>
);

// The output of one build, fetched from the character offset already shown and
// refreshed while the build runs.
const BuildLog = ({ job }: { job: BuildJobRecord }) => {
  const [text, setText] = useState('');
  const offset = useRef(0);
  const box = useRef<HTMLPreElement>(null);

  useEffect(() => {
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    const poll = async () => {
      let finished = false;
      try {
        const chunk = await api.getBuildJobLog(job.id, offset.current);
        if (stopped) return;
        if (chunk.log) setText(previous => previous + chunk.log);
        offset.current = chunk.length;
        finished = chunk.status !== 'queued' && chunk.status !== 'running';
      } catch {
        // Try again on the next tick.
      }
      if (!stopped && !finished) timer = setTimeout(poll, 2000);
    };
    poll();
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [job.id]);

  useEffect(() => {
    // Follow the output unless the reader scrolled up.
    const element = box.current;
    if (element && element.scrollHeight - element.scrollTop - element.clientHeight < 80) {
      element.scrollTop = element.scrollHeight;
    }
  }, [text]);

  return (
    <pre
      ref={box}
      className="max-h-80 overflow-auto rounded-md border bg-muted/40 p-3 font-mono text-xs leading-relaxed">
      {text || (isActive(job) ? 'Waiting for output…' : 'No output was recorded.')}
    </pre>
  );
};

const REMOTE_BUILD_COMMAND = 'eoas build --remote --profile production';

// Builds the server runs itself (`eoas build --remote`): queue, live status,
// log and cancel. A finished one links to the build it produced. With none yet
// it says how to start one, so the feature is visible before it is first used.
export const ServerBuilds = () => {
  const { selectedAppId } = useSelectedApp();
  const { toast } = useToast();
  const queryClient = useQueryClient();
  const [openLog, setOpenLog] = useState<number | null>(null);

  const jobsQuery = useQuery({
    queryKey: ['buildJobs', selectedAppId],
    queryFn: () => api.getBuildJobs(),
    enabled: !!selectedAppId,
    // Poll only while something is queued or running.
    refetchInterval: query => (query.state.data?.some(isActive) ? 3000 : false),
  });
  const cancelMutation = useMutation({
    mutationFn: (jobId: number) => api.cancelBuildJob(jobId),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['buildJobs', selectedAppId] }),
    onError: (error: Error) =>
      toast({ title: 'Could not cancel', description: error.message, variant: 'destructive' }),
  });

  // A finished job refreshes the builds table, where its APK now is.
  const finished = (jobsQuery.data ?? []).filter(job => job.status === 'succeeded').length;
  useEffect(() => {
    queryClient.invalidateQueries({ queryKey: ['builds', selectedAppId] });
  }, [finished, queryClient, selectedAppId]);

  const jobs = (jobsQuery.data ?? []).slice(0, 10);
  // Nothing to show while loading, or on a server that cannot list them.
  if (jobsQuery.isLoading || jobsQuery.isError) return null;

  if (!jobs.length) {
    return (
      <div className="mb-6">
        <h2 className="mb-2 text-sm font-medium">Server builds</h2>
        <div className="rounded-lg border bg-card p-4 text-sm text-muted-foreground">
          No server builds yet. Run{' '}
          <span className="rounded border bg-muted px-1.5 py-0.5 font-mono text-xs text-foreground">
            {REMOTE_BUILD_COMMAND}
          </span>{' '}
          in your Expo project to build the APK on this server; its status and log will show here.
        </div>
      </div>
    );
  }

  return (
    <div className="mb-6">
      <h2 className="mb-2 text-sm font-medium">Server builds</h2>
      <div className="divide-y rounded-lg border bg-card">
        {jobs.map(job => (
          <div key={job.id} className="p-3">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <StatusBadge status={job.status} />
              <span className="font-medium">{job.profile}</span>
              <Badge variant="outline">{job.channel}</Badge>
              {job.details.commitHash && (
                <span className="font-mono text-xs text-muted-foreground">
                  {job.details.commitHash.slice(0, 7)}
                </span>
              )}
              <span
                className="text-xs text-muted-foreground"
                title={formatTimestamp(job.createdAt, true) ?? undefined}>
                {formatRelativeTimestamp(job.createdAt)}
                {job.requestedBy ? ` by ${job.requestedBy}` : ''}
              </span>
              <span className="ml-auto flex items-center gap-2">
                {job.status === 'succeeded' && job.buildId && (
                  <Link to={`/builds/${job.buildId}`} className="text-xs hover:underline">
                    Open build
                  </Link>
                )}
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => setOpenLog(openLog === job.id ? null : job.id)}>
                  {openLog === job.id ? 'Hide log' : 'Log'}
                </Button>
                {isActive(job) && (
                  <Button
                    size="sm"
                    variant="destructive"
                    disabled={cancelMutation.isPending || job.cancelRequested}
                    onClick={() => cancelMutation.mutate(job.id)}>
                    {job.cancelRequested ? 'Canceling…' : 'Cancel'}
                  </Button>
                )}
              </span>
            </div>
            {job.error && job.status === 'failed' && (
              <p className="mt-2 text-xs text-destructive">{job.error}</p>
            )}
            {openLog === job.id && (
              <div className="mt-3">
                <BuildLog job={job} />
              </div>
            )}
          </div>
        ))}
      </div>
    </div>
  );
};
