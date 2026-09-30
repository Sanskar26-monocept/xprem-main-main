import type { BuildRecord, UpdateFeedRecord } from '@/lib/api';
import { updateDetailsPath, updateTitle } from '@/lib/update-format';

// One publish: the updates a single `eoas publish` created, one per platform.
// Grouped the way the Update groups page groups them, so a row here opens the
// same thing a row there does.
export type PublishedGroup = {
  key: string;
  createdAt: string;
  title: string;
  commitHash: string;
  branch: string;
  runtimeVersion: string;
  platforms: string[];
  path: string;
};

export const groupUpdates = (updates: UpdateFeedRecord[]): PublishedGroup[] => {
  const byKey = new Map<string, UpdateFeedRecord[]>();
  for (const update of updates) {
    const key = update.publishGroup
      ? `group:${update.publishGroup}`
      : `update:${update.updateId}:${update.branch}`;
    const members = byKey.get(key);
    if (members) members.push(update);
    else byKey.set(key, [update]);
  }
  return Array.from(byKey, ([key, members]) => {
    const primary = members[0];
    return {
      key,
      createdAt: primary.createdAt,
      title: updateTitle(primary.message, primary.commitHash) || 'Untitled update',
      commitHash: primary.commitHash,
      branch: primary.branch,
      runtimeVersion: primary.runtimeVersion,
      platforms: Array.from(new Set(members.map(member => member.platform))).sort(),
      path: updateDetailsPath(primary, 'updates'),
    };
  });
};

const PLATFORM_NAMES: Record<string, string> = { android: 'Android', ios: 'iOS' };

// "Android and iOS", the way EAS words an update's platforms.
export const platformNames = (platforms: string[]) => {
  const names = platforms.map(platform => PLATFORM_NAMES[platform] ?? platform);
  return names.length > 1
    ? `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`
    : names[0];
};

// A dashboard rollback stores no commit, so there is nothing to shorten.
export const shortCommit = (commitHash: string | undefined) =>
  commitHash && commitHash.length >= 7 ? commitHash.slice(0, 7) : undefined;

// The profile the CLI reported. XpremDemo sends "release"; eoas sends the
// eas.json profile name. A build from an older CLI names none and is taken for
// a distribution build, which is what every build before profiles was.
export const isDevelopmentBuild = (build: BuildRecord) =>
  /dev|debug/i.test(build.buildProfile ?? '');

export const byNewest = (a: { createdAt: string }, b: { createdAt: string }) =>
  new Date(b.createdAt).getTime() - new Date(a.createdAt).getTime();
