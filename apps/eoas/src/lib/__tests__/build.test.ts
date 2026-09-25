/* eslint-disable node/no-sync */
import fs from 'fs-extra';
import os from 'os';
import path from 'path';
import { afterEach, describe, expect, it } from 'vitest';

import { RELEASE_APK_DIR, buildUploadUrl, findReleaseApkAsync, formatSize } from '../build';

describe('findReleaseApkAsync', () => {
  const dirs: string[] = [];
  afterEach(() => {
    dirs.splice(0).forEach(dir => {
      fs.removeSync(dir);
    });
  });

  function projectWith(files: string[]): string {
    const projectDir = fs.mkdtempSync(path.join(os.tmpdir(), 'eoas-build-'));
    dirs.push(projectDir);
    const outputDir = path.join(projectDir, RELEASE_APK_DIR);
    fs.mkdirpSync(outputDir);
    files.forEach(file => {
      fs.writeFileSync(path.join(outputDir, file), 'apk');
    });
    return projectDir;
  }

  it('returns null when nothing was built', async () => {
    const projectDir = fs.mkdtempSync(path.join(os.tmpdir(), 'eoas-build-'));
    dirs.push(projectDir);
    expect(await findReleaseApkAsync(projectDir)).toBeNull();
    expect(await findReleaseApkAsync(projectWith(['output-metadata.json']))).toBeNull();
  });

  it('picks app-release.apk', async () => {
    const projectDir = projectWith(['output-metadata.json', 'app-release.apk']);
    expect(path.basename((await findReleaseApkAsync(projectDir))!)).toBe('app-release.apk');
  });

  it('prefers the universal APK of an ABI split', async () => {
    const projectDir = projectWith([
      'app-arm64-v8a-release.apk',
      'app-universal-release.apk',
      'app-x86-release.apk',
    ]);
    expect(path.basename((await findReleaseApkAsync(projectDir))!)).toBe(
      'app-universal-release.apk'
    );
  });
});

describe('buildUploadUrl', () => {
  it('names the channel as the branch segment and carries the metadata', () => {
    const url = new URL(
      buildUploadUrl('https://ota.example.com/xprem', 'app-1', {
        channel: 'pr 12',
        runtimeVersion: '1.0.0',
        appVersion: '1.2.0',
        versionCode: '12',
        message: 'Fix login\n\nbody that is dropped',
        fileName: 'app-release.apk',
      })
    );
    expect(url.pathname).toBe('/xprem/app-1/uploadBuild/pr%2012');
    expect(url.searchParams.get('platform')).toBe('android');
    expect(url.searchParams.get('message')).toBe('Fix login');
    expect(url.searchParams.get('versionCode')).toBe('12');
    expect(url.searchParams.has('commitHash')).toBe(false);
    expect(url.searchParams.has('gitDirty')).toBe(false);
    expect(url.searchParams.has('buildDurationMs')).toBe(false);
  });

  it('carries how the build was made', () => {
    const url = new URL(
      buildUploadUrl('https://ota.example.com', 'app-1', {
        channel: 'production',
        fileName: 'app-release.apk',
        buildProfile: 'release',
        gitBranch: 'main',
        gitDirty: false,
        sdkVersion: '57.0.0',
        cliVersion: 'eoas 2.3.0',
        buildHost: 'Linux x64',
        buildDurationMs: 0,
      })
    );
    expect(url.searchParams.get('gitDirty')).toBe('false');
    expect(url.searchParams.get('buildDurationMs')).toBe('0');
    expect(url.searchParams.get('buildHost')).toBe('Linux x64');
  });
});

describe('formatSize', () => {
  it('uses MB above a megabyte', () => {
    expect(formatSize(52_428_800)).toBe('50.0 MB');
    expect(formatSize(1500)).toBe('2 KB');
  });
});
