import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { File, Folder, FolderMinus, FolderOpen, FolderPlus, Package } from 'lucide-react';
import { api, ApiProblemError, BuildEntry } from '@/lib/api';
import { useSelectedApp } from '@/lib/SelectedAppContext';
import { Skeleton } from '@/components/ui/skeleton';
import { formatSize } from '@/pages/Builds/format';

type TreeNode = {
  name: string;
  path: string;
  size: number;
  files: number;
  children: Map<string, TreeNode> | null; // null for a file
};

// Turns the archive's flat paths into folders, each carrying the total size
// and file count beneath it.
const buildTree = (entries: BuildEntry[], rootName: string): TreeNode => {
  const root: TreeNode = { name: rootName, path: '', size: 0, files: 0, children: new Map() };
  for (const entry of entries) {
    const parts = entry.path.split('/').filter(Boolean);
    let node = root;
    node.size += entry.size;
    node.files += 1;
    parts.forEach((part, index) => {
      const isFile = index === parts.length - 1;
      let child = node.children!.get(part);
      if (!child) {
        child = {
          name: part,
          path: parts.slice(0, index + 1).join('/'),
          size: 0,
          files: 0,
          children: isFile ? null : new Map(),
        };
        node.children!.set(part, child);
      }
      child.size += entry.size;
      child.files += 1;
      node = child;
    });
  }
  return root;
};

// Folders first, then files, each alphabetically: the order EAS shows.
const sortedChildren = (node: TreeNode) =>
  [...(node.children?.values() ?? [])].sort((a, b) => {
    if (!a.children !== !b.children) return a.children ? -1 : 1;
    return a.name.localeCompare(b.name);
  });

const TreeRow = ({
  node,
  depth,
  expanded,
  toggle,
}: {
  node: TreeNode;
  depth: number;
  expanded: Set<string>;
  toggle: (path: string) => void;
}) => {
  const isFolder = node.children !== null;
  const isOpen = expanded.has(node.path);
  const Icon = !isFolder
    ? File
    : depth === 0
      ? isOpen
        ? FolderOpen
        : Folder
      : isOpen
        ? FolderMinus
        : FolderPlus;
  return (
    <>
      <button
        type="button"
        disabled={!isFolder}
        onClick={() => toggle(node.path)}
        className="flex w-full items-center gap-2 rounded-md py-1 pr-2 text-left text-sm hover:bg-accent/60 disabled:cursor-default disabled:hover:bg-transparent"
        style={{ paddingLeft: `${depth * 18 + 8}px` }}
        title={isFolder ? `${node.files.toLocaleString()} files` : node.path}>
        <Icon className="h-4 w-4 shrink-0 text-muted-foreground" />
        <span className="min-w-0 flex-1 truncate">{node.name}</span>
        <span className="shrink-0 font-mono text-xs text-muted-foreground">
          {formatSize(node.size)}
        </span>
      </button>
      {isFolder &&
        isOpen &&
        sortedChildren(node).map(child => (
          <TreeRow
            key={child.path}
            node={child}
            depth={depth + 1}
            expanded={expanded}
            toggle={toggle}
          />
        ))}
    </>
  );
};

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
  const tree = useMemo(
    () => (contentsQuery.data ? buildTree(contentsQuery.data, fileName) : null),
    [contentsQuery.data, fileName]
  );
  // The root starts open, the way EAS lists the project's top level.
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set(['']));
  const toggle = (path: string) =>
    setExpanded(current => {
      const next = new Set(current);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return next;
    });

  return (
    <section className="space-y-3">
      <div className="flex items-center gap-3">
        <Package className="h-5 w-5 text-muted-foreground" />
        <h2 className="font-semibold">APK contents</h2>
        {tree && (
          <span className="text-sm text-muted-foreground">
            {tree.files.toLocaleString()} files · {formatSize(tree.size)} uncompressed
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
              : "This server can't list build contents yet. It needs the latest xprem server version."}
          </p>
        ) : tree ? (
          <TreeRow node={tree} depth={0} expanded={expanded} toggle={toggle} />
        ) : null}
      </div>
    </section>
  );
};
