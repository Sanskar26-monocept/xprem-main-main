import fs from 'fs-extra';
import os from 'os';
import path from 'path';
import { afterEach, describe, expect, it } from 'vitest';

import { resolveBuildProfileAsync } from '../buildProfile';
import { createSourceArchiveAsync } from '../sourceArchive';

const dirs: string[] = [];
async function project(eas?: unknown): Promise<string> {
  const dir = await fs.mkdtemp(path.join(os.tmpdir(), 'eoas-profile-'));
  dirs.push(dir);
  if (eas) {
    await fs.writeJson(path.join(dir, 'eas.json'), eas);
  }
  return dir;
}

afterEach(async () => {
  await Promise.all(dirs.splice(0).map(dir => fs.remove(dir)));
});

describe('resolveBuildProfileAsync', () => {
  it('uses the profile name as the channel without an eas.json', async () => {
    expect(await resolveBuildProfileAsync(await project(), 'staging')).toEqual({
      name: 'staging',
      channel: 'staging',
      env: {},
      gradleCommand: 'assembleRelease',
    });
  });

  it('flattens extends and merges env, the child winning', async () => {
    const dir = await project({
      build: {
        base: {
          env: { A: '1', B: '1' },
          android: { buildType: 'apk', gradleCommand: ':app:assembleRelease' },
        },
        preview: { extends: 'base', channel: 'preview-ch', env: { B: '2' } },
      },
    });
    expect(await resolveBuildProfileAsync(dir, 'preview')).toEqual({
      name: 'preview',
      channel: 'preview-ch',
      env: { A: '1', B: '2' },
      gradleCommand: 'assembleRelease',
    });
  });

  it('defaults the channel to the profile name', async () => {
    const dir = await project({ build: { production: {}, preview: {} } });
    expect((await resolveBuildProfileAsync(dir, 'preview')).channel).toBe('preview');
  });

  it('names the available profiles when one is unknown', async () => {
    const dir = await project({ build: { production: {}, preview: {} } });
    await expect(resolveBuildProfileAsync(dir, 'nope')).rejects.toThrow(/production, preview/);
  });

  it('refuses an aab build type and a non-assemble Gradle task', async () => {
    const aab = await project({ build: { x: { android: { buildType: 'app-bundle' } } } });
    await expect(resolveBuildProfileAsync(aab, 'x')).rejects.toThrow(/buildType/);
    const task = await project({ build: { x: { android: { gradleCommand: ':app:clean' } } } });
    await expect(resolveBuildProfileAsync(task, 'x')).rejects.toThrow(/gradleCommand/);
  });

  it('refuses a profile that extends itself', async () => {
    const dir = await project({ build: { a: { extends: 'b' }, b: { extends: 'a' } } });
    await expect(resolveBuildProfileAsync(dir, 'a')).rejects.toThrow(/extends itself/);
  });
});

describe('createSourceArchiveAsync', () => {
  it('packs regular files as a gzip tar and skips directories', async () => {
    const dir = await project();
    await fs.outputFile(path.join(dir, 'package.json'), '{}');
    await fs.outputFile(path.join(dir, 'src', 'a.ts'), 'a');
    const { archive, count } = await createSourceArchiveAsync(dir, [
      'package.json',
      'src/a.ts',
      'src',
    ]);
    expect(count).toBe(2);
    // gzip magic number
    expect([archive[0], archive[1]]).toEqual([0x1f, 0x8b]);
  });
});
