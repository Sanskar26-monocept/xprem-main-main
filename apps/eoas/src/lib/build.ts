import spawnAsync from '@expo/spawn-async';
import fs from 'fs-extra';
import os from 'os';
import path from 'path';

// Where `gradlew assembleRelease` writes the APK of the app module.
export const RELEASE_APK_DIR = path.join('android', 'app', 'build', 'outputs', 'apk', 'release');

// The most project files the server records for one build.
const MAX_PROJECT_FILES = 50_000;

// listProjectFilesAsync lists the project the build was made from the way git
// sees it: tracked files plus untracked ones that are not ignored, so
// node_modules and build output stay out. Paths only. Null outside a git
// checkout.
export async function listProjectFilesAsync(projectDir: string): Promise<string[] | null> {
  try {
    const { stdout } = await spawnAsync(
      'git',
      ['ls-files', '-z', '--cached', '--others', '--exclude-standard'],
      { cwd: projectDir }
    );
    const unique = [...new Set(stdout.split('\0').filter(Boolean))];
    // --cached still names files deleted from the working tree.
    const present = await Promise.all(
      unique.map(async file => ((await fs.pathExists(path.join(projectDir, file))) ? file : null))
    );
    return present.filter((file): file is string => file !== null).slice(0, MAX_PROJECT_FILES);
  } catch {
    return null;
  }
}

// projectFilesUrl is where the listing of a just-uploaded build goes: under
// the same channel as the upload, so the same API key rules apply.
export function projectFilesUrl(
  serverUrl: string,
  appId: string,
  channel: string,
  buildId: number
): string {
  return `${serverUrl}/${encodeURIComponent(appId)}/uploadBuild/${encodeURIComponent(
    channel
  )}/${buildId}/projectFiles`;
}

export type BuildMetadata = {
  channel: string;
  runtimeVersion?: string;
  appVersion?: string;
  versionCode?: string;
  message?: string;
  commitHash?: string;
  fileName: string;
  // How the binary was made, shown on the build's page in the dashboard.
  buildProfile?: string;
  gitBranch?: string;
  gitDirty?: boolean;
  sdkVersion?: string;
  cliVersion?: string;
  buildHost?: string;
  // Absent when an existing APK was uploaded (--apk) instead of built.
  buildDurationMs?: number;
};

// describeBuildHost names the machine the way the dashboard shows it
// ("Windows x64").
export function describeBuildHost(): string {
  const names: Record<string, string> = { win32: 'Windows', darwin: 'macOS', linux: 'Linux' };
  return `${names[process.platform] ?? process.platform} ${os.arch()}`;
}

// What the server answers an upload with (handlers.BuildResponse).
export type UploadedBuild = {
  id: number;
  channel: string;
  fileName: string;
  size: number;
  shareUrl: string;
  downloadUrl: string;
  // Absent from servers older than build expiry.
  expiresAt?: string;
};

// findReleaseApk returns the APK the release build produced. With ABI splits
// Gradle writes one file per ABI; the universal one installs everywhere, so
// it wins, then app-release.apk, then the newest file.
export async function findReleaseApkAsync(projectDir: string): Promise<string | null> {
  const dir = path.join(projectDir, RELEASE_APK_DIR);
  const list = async (folder: string): Promise<string[]> =>
    (await fs.pathExists(folder))
      ? (await fs.readdir(folder))
          .filter(name => name.toLowerCase().endsWith('.apk'))
          .map(name => path.join(folder, name))
      : [];
  let apks = await list(dir);
  if (!apks.length) {
    // A profile's Gradle task may build another variant (assembleDebug,
    // assemblePreviewRelease), which lands in a sibling folder.
    const root = path.dirname(dir);
    const variants = (await fs.pathExists(root)) ? await fs.readdir(root) : [];
    apks = (await Promise.all(variants.map(variant => list(path.join(root, variant))))).flat();
  }
  if (!apks.length) {
    return null;
  }
  const byName = (pattern: RegExp): string | undefined =>
    apks.find(file => pattern.test(path.basename(file)));
  const preferred = byName(/universal/i) ?? byName(/^app-release\.apk$/i);
  if (preferred) {
    return preferred;
  }
  const withTimes = await Promise.all(
    apks.map(async file => ({ file, mtimeMs: (await fs.stat(file)).mtimeMs }))
  );
  return withTimes.sort((a, b) => b.mtimeMs - a.mtimeMs)[0].file;
}

// buildUploadUrl names the server route, whose {BRANCH} segment is the channel:
// an API key's branch rules judge the upload like a publish to that branch.
export function buildUploadUrl(serverUrl: string, appId: string, metadata: BuildMetadata): string {
  const url = new URL(
    `${serverUrl}/${encodeURIComponent(appId)}/uploadBuild/${encodeURIComponent(metadata.channel)}`
  );
  url.searchParams.set('platform', 'android');
  url.searchParams.set('fileName', metadata.fileName);
  const optional: [string, string | undefined][] = [
    ['runtimeVersion', metadata.runtimeVersion],
    ['appVersion', metadata.appVersion],
    ['versionCode', metadata.versionCode],
    // Only the subject travels: the server keeps nothing more, and a long
    // commit body would bloat the URL.
    ['message', metadata.message?.split('\n')[0].trim().slice(0, 255)],
    ['commitHash', metadata.commitHash],
    ['buildProfile', metadata.buildProfile],
    ['gitBranch', metadata.gitBranch],
    ['gitDirty', metadata.gitDirty === undefined ? undefined : String(metadata.gitDirty)],
    ['sdkVersion', metadata.sdkVersion],
    ['cliVersion', metadata.cliVersion],
    ['buildHost', metadata.buildHost],
    [
      'buildDurationMs',
      metadata.buildDurationMs === undefined ? undefined : String(metadata.buildDurationMs),
    ],
  ];
  for (const [key, value] of optional) {
    if (value) {
      url.searchParams.set(key, value);
    }
  }
  return url.toString();
}

export function formatSize(bytes: number): string {
  return bytes >= 1 << 20
    ? `${(bytes / (1 << 20)).toFixed(1)} MB`
    : `${Math.ceil(bytes / 1024)} KB`;
}
