import { Link } from 'react-router';
import { Activity, LayoutGrid, NotebookText } from 'lucide-react';
import { api } from '@/lib/api';
import { useSelectedApp } from '@/lib/SelectedAppContext';

export type ProjectTab = 'overview' | 'activity';

const TABS: Array<{ value: ProjectTab; label: string; icon: typeof Activity }> = [
  { value: 'overview', label: 'Overview', icon: LayoutGrid },
  { value: 'activity', label: 'Activity', icon: Activity },
];

// The top of a project's page on EAS: the app's tile and name, a way to its
// details, and the Overview / Activity switch. The tile is the app's uploaded
// icon, or the name's first letter when it has none.
export const ProjectHeader = ({
  tab,
  onTabChange,
}: {
  tab: ProjectTab;
  onTabChange: (tab: ProjectTab) => void;
}) => {
  const { apps, selectedAppId } = useSelectedApp();
  const appId = selectedAppId ?? api.getAppId();
  const current = apps.find(app => app.id === appId);
  const name = current?.name || 'Untitled app';
  const icon = current?.icon;

  return (
    <header className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="flex min-w-0 items-center gap-4">
          {icon ? (
            <img
              src={icon}
              alt=""
              className="h-16 w-16 shrink-0 rounded-2xl bg-muted object-cover shadow-card"
            />
          ) : (
            <div
              aria-hidden
              className="flex h-16 w-16 shrink-0 items-center justify-center rounded-2xl bg-gradient-to-br from-sky-400 to-blue-600 font-display text-3xl font-semibold text-white shadow-card">
              {name.charAt(0).toUpperCase()}
            </div>
          )}
          <div className="min-w-0">
            <h1 className="truncate font-display text-[26px] font-semibold tracking-tight">
              {name}
            </h1>
            <p className="truncate font-mono text-xs text-muted-foreground" title="App ID">
              {appId}
            </p>
          </div>
        </div>
        <Link
          to="/app-info"
          className="inline-flex h-10 items-center gap-2 rounded-full border bg-card px-4 text-sm font-medium hover:bg-accent">
          <NotebookText className="h-4 w-4" />
          Details
        </Link>
      </div>

      <nav className="flex items-center gap-2 border-b pb-4" aria-label="Project views">
        {TABS.map(({ value, label, icon: Icon }) => {
          const selected = value === tab;
          return (
            <button
              key={value}
              type="button"
              aria-current={selected ? 'page' : undefined}
              onClick={() => onTabChange(value)}
              className={`inline-flex h-10 items-center gap-2 rounded-full px-4 text-sm font-medium transition-colors ${
                selected
                  ? 'border bg-card text-foreground shadow-card'
                  : 'text-muted-foreground hover:text-foreground'
              }`}>
              <Icon className={`h-4 w-4 ${selected ? 'text-primary' : ''}`} />
              {label}
            </button>
          );
        })}
      </nav>
    </header>
  );
};
