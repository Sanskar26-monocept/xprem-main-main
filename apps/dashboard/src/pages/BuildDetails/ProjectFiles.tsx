import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Box, CircleHelp } from 'lucide-react';
import { api, ApiProblemError } from '@/lib/api';
import { useSelectedApp } from '@/lib/SelectedAppContext';
import { Skeleton } from '@/components/ui/skeleton';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { FileTree } from './FileTree';

// The files of the project a build was made from, as the upload script listed
// them: the counterpart of EAS's "Project archive content".
export const ProjectFiles = ({ buildId }: { buildId: number }) => {
  const { selectedAppId } = useSelectedApp();
  const filesQuery = useQuery({
    queryKey: ['build-project-files', selectedAppId, buildId],
    queryFn: () => api.getBuildProjectFiles(buildId),
    enabled: !!selectedAppId,
    staleTime: Infinity, // recorded once, never replaced
    retry: false,
  });
  const files = filesQuery.data?.files;
  const entries = useMemo(() => files?.map(path => ({ path })) ?? [], [files]);

  return (
    <section className="space-y-3">
      <div className="flex items-center gap-3">
        <Box className="h-5 w-5 text-muted-foreground" />
        <h3 className="font-semibold">Project archive content</h3>
        <TooltipProvider delayDuration={150}>
          <Tooltip>
            <TooltipTrigger asChild>
              <button
                type="button"
                className="text-muted-foreground hover:text-foreground"
                aria-label="About this listing">
                <CircleHelp className="h-4 w-4" />
              </button>
            </TooltipTrigger>
            <TooltipContent className="max-w-xs text-sm leading-snug">
              This is a listing of the files in the project the build was made from, sent by the
              upload script. It is not your source code: ReleaseX never receives the project, so its
              files can't be downloaded or recovered from here.
            </TooltipContent>
          </Tooltip>
        </TooltipProvider>
      </div>
      <div className="max-h-[28rem] overflow-y-auto rounded-xl border p-2">
        {filesQuery.isLoading ? (
          <div className="space-y-2 p-2">
            {Array.from({ length: 6 }, (_, i) => (
              <Skeleton key={i} className="h-5 w-full" />
            ))}
          </div>
        ) : filesQuery.error ? (
          <p className="p-3 text-sm text-muted-foreground">
            {filesQuery.error instanceof ApiProblemError
              ? filesQuery.error.detail
              : "This server can't show project files yet. It needs the latest ReleaseX server version."}
          </p>
        ) : files == null ? (
          <p className="p-3 text-sm text-muted-foreground">
            Not recorded for this build. Builds uploaded with the latest upload script list their
            project files here.
          </p>
        ) : files.length === 0 ? (
          <p className="p-3 text-sm text-muted-foreground">The project had no files to list.</p>
        ) : (
          <FileTree entries={entries} rootName="project" />
        )}
      </div>
    </section>
  );
};
