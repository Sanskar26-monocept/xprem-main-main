import { useMemo, useState } from 'react';
import { File, FileText, Folder, FolderMinus, FolderOpen, FolderPlus } from 'lucide-react';
import { formatSize } from '@/pages/Builds/format';

// A file to place in the tree; size is shown when every entry has one.
export type FileTreeEntry = { path: string; size?: number };

type TreeNode = {
  name: string;
  path: string;
  size: number;
  files: number;
  children: Map<string, TreeNode> | null; // null for a file
};

// Turns flat paths into folders, each carrying the total size and file count
// beneath it.
const buildTree = (entries: FileTreeEntry[], rootName: string): TreeNode => {
  const root: TreeNode = { name: rootName, path: '', size: 0, files: 0, children: new Map() };
  for (const entry of entries) {
    const parts = entry.path.split('/').filter(Boolean);
    const size = entry.size ?? 0;
    let node = root;
    node.size += size;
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
      child.size += size;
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

const TEXT_FILE =
  /\.(md|mdx|txt|json|jsonc|js|jsx|mjs|cjs|ts|tsx|ya?ml|xml|gradle|properties|plist|html|css|sh|kt|java|swift)$/i;

const TreeRow = ({
  node,
  depth,
  showSizes,
  expanded,
  toggle,
}: {
  node: TreeNode;
  depth: number;
  showSizes: boolean;
  expanded: Set<string>;
  toggle: (path: string) => void;
}) => {
  const isFolder = node.children !== null;
  const isOpen = expanded.has(node.path);
  const Icon = !isFolder
    ? TEXT_FILE.test(node.name)
      ? FileText
      : File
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
        {showSizes && (
          <span className="shrink-0 font-mono text-xs text-muted-foreground">
            {formatSize(node.size)}
          </span>
        )}
      </button>
      {isFolder &&
        isOpen &&
        sortedChildren(node).map(child => (
          <TreeRow
            key={child.path}
            node={child}
            depth={depth + 1}
            showSizes={showSizes}
            expanded={expanded}
            toggle={toggle}
          />
        ))}
    </>
  );
};

// A collapsible folder tree of paths, opened at the root like EAS's archive
// listing.
export const FileTree = ({ entries, rootName }: { entries: FileTreeEntry[]; rootName: string }) => {
  const tree = useMemo(() => buildTree(entries, rootName), [entries, rootName]);
  const showSizes = entries.length > 0 && entries.every(entry => entry.size !== undefined);
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set(['']));
  const toggle = (path: string) =>
    setExpanded(current => {
      const next = new Set(current);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return next;
    });
  return (
    <TreeRow node={tree} depth={0} showSizes={showSizes} expanded={expanded} toggle={toggle} />
  );
};
