import { useQuery } from '@tanstack/react-query';
import { Package } from 'lucide-react';
import { api, ApiProblemError } from '@/lib/api';
import { useSelectedApp } from '@/lib/SelectedAppContext';
import { Skeleton } from '@/components/ui/skeleton';
import { formatSize } from '@/pages/Builds/format';
import { FileTree } from './FileTree';

// What the uploaded APK holds, browsable like EAS's project archive: EAS
// builds from an uploaded project, while xprem only ever receives the binary.
export const ApkContents = ({ buildId, fileName }: { buildId: number; fileName: string }) => {
  const { selectedAppId } = useSelectedApp();
  const contentsQuery = useQuery({
    queryKey: ['build-contents', selectedAppId, buildId],
    queryFn: () => api.getBuildContents(buildId),
    enabled: !!selectedAppId,
    staleTime: Infinity, // an uploaded build never changes
    retry: false,
  });
  const entries = contentsQuery.data;
  const totalSize = entries?.reduce((sum, entry) => sum + entry.size, 0) ?? 0;

  return (
    <section className="space-y-3">
      <div className="flex items-center gap-3">
        <Package className="h-5 w-5 text-muted-foreground" />
        <h2 className="font-semibold">APK contents</h2>
        {entries && (
          <span className="text-sm text-muted-foreground">
            {entries.length.toLocaleString()} files · {formatSize(totalSize)} uncompressed
          </span>
        )}
      </div>
      <div className="max-h-[32rem] overflow-y-auto rounded-xl border bg-card p-2 shadow-card">
        {contentsQuery.isLoading ? (
          <div className="space-y-2 p-2">
            {Array.from({ length: 8 }, (_, i) => (
              <Skeleton key={i} className="h-5 w-full" />
            ))}
          </div>
        ) : contentsQuery.error ? (
          <p className="p-3 text-sm text-muted-foreground">
            {contentsQuery.error instanceof ApiProblemError
              ? contentsQuery.error.detail
              : "This server can't list build contents yet. It needs the latest ReleaseX server version."}
          </p>
        ) : entries ? (
          <FileTree entries={entries} rootName={fileName} />
        ) : null}
      </div>
    </section>
  );
};
