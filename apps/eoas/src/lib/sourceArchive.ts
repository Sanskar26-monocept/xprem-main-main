import fs from 'fs-extra';
import path from 'path';
import { promisify } from 'util';
import zlib from 'zlib';

const gzipAsync = promisify(zlib.gzip);

// A dependency-free tar writer: the server reads the project as a
// gzip-compressed tar, and git's file list decides what goes in.

const BLOCK = 512;

function octal(value: number, length: number): string {
  return value.toString(8).padStart(length - 1, '0') + '\0';
}

function tarHeader(name: string, size: number, mode: number, typeflag: string): Buffer {
  const block = Buffer.alloc(BLOCK);
  const fields: [number, string][] = [
    [0, name.slice(0, 100)],
    [100, octal(mode, 8)],
    [108, octal(0, 8)],
    [116, octal(0, 8)],
    [124, octal(size, 12)],
    [136, octal(0, 12)],
    [148, '        '],
    [156, typeflag],
    [257, 'ustar\0'],
    [263, '00'],
  ];
  for (const [offset, value] of fields) {
    block.write(value, offset, 'latin1');
  }
  let sum = 0;
  for (const byte of block) {
    sum += byte;
  }
  block.write(octal(sum, 7) + ' ', 148, 'latin1');
  return block;
}

const padding = (length: number): Buffer => Buffer.alloc((BLOCK - (length % BLOCK)) % BLOCK);

function tarEntry(name: string, content: Buffer, mode: number): Buffer {
  const parts: Buffer[] = [];
  // Names over 100 bytes travel in a preceding PAX record.
  if (Buffer.byteLength(name) > 100) {
    const rest = ` path=${name}\n`;
    // The record starts with its own length, in decimal.
    let record = rest;
    for (let length = Buffer.byteLength(rest) + 1; ; length++) {
      const candidate = `${length}${rest}`;
      if (Buffer.byteLength(candidate) === length) {
        record = candidate;
        break;
      }
    }
    const body = Buffer.from(record);
    parts.push(tarHeader('PaxHeader', body.length, 0o644, 'x'), body, padding(body.length));
  }
  parts.push(tarHeader(name, content.length, mode, '0'), content, padding(content.length));
  return Buffer.concat(parts);
}

// createSourceArchiveAsync packs files (paths relative to projectDir). Links
// and anything that is not a regular file are skipped: the server never
// creates them.
export async function createSourceArchiveAsync(
  projectDir: string,
  files: string[]
): Promise<{ archive: Buffer; count: number }> {
  const chunks: Buffer[] = [];
  let count = 0;
  for (const file of files) {
    const full = path.join(projectDir, file);
    const stat = await fs.lstat(full);
    if (!stat.isFile()) {
      continue;
    }
    chunks.push(
      tarEntry(file.replace(/\\/g, '/'), await fs.readFile(full), stat.mode & 0o111 ? 0o755 : 0o644)
    );
    count++;
  }
  chunks.push(Buffer.alloc(BLOCK * 2));
  return { archive: await gzipAsync(Buffer.concat(chunks)), count };
}
