/** One entry of a tar archive. */
export interface TarEntry {
  /** The path in the archive, with `/` between its parts. */
  name: string;
  type: 'file' | 'directory' | 'symlink';
  mode: number;
  /** In seconds since 1970. */
  mtime: number;
  /** Bytes of content that follow, for files. */
  size?: number;
  /** Where a symbolic link points to. */
  linkName?: string;
}

const BLOCK_BYTES = 512;
const TYPE_FLAGS = { file: '0', directory: '5', symlink: '2', pax: 'x' } as const;
/** The largest number the size field holds: 11 octal digits. */
const MAX_SIZE = 8 ** 11 - 1;

const encoder = new TextEncoder();

/** Zeros up to the next full block. */
export function tarPadding(size: number): Uint8Array {
  return new Uint8Array((BLOCK_BYTES - (size % BLOCK_BYTES)) % BLOCK_BYTES);
}

/** The two empty blocks at the end of an archive. */
export const TAR_END = new Uint8Array(2 * BLOCK_BYTES);

function header(name: Uint8Array, typeFlag: string, entry: { mode: number; mtime: number; size: number }, linkName: Uint8Array): Uint8Array {
  const block = new Uint8Array(BLOCK_BYTES);
  const octal = (value: number, offset: number, length: number): void => {
    block.set(encoder.encode(`${Math.floor(value).toString(8).padStart(length - 1, '0')}\0`), offset);
  };
  block.set(name.subarray(0, 100), 0);
  octal(entry.mode & 0o7777, 100, 8);
  octal(0, 108, 8);
  octal(0, 116, 8);
  octal(entry.size, 124, 12);
  octal(Math.max(0, entry.mtime), 136, 12);
  block.fill(0x20, 148, 156);
  block.set(encoder.encode(typeFlag), 156);
  block.set(linkName.subarray(0, 100), 157);
  block.set(encoder.encode('ustar\u000000'), 257);
  const checksum = block.reduce((sum, byte) => sum + byte, 0);
  block.set(encoder.encode(`${checksum.toString(8).padStart(6, '0')}\0 `), 148);
  return block;
}

/** One `length key=value` line of an extended header; the length counts its own digits. */
function paxRecord(key: string, value: string): string {
  const rest = encoder.encode(` ${key}=${value}\n`).byteLength;
  let length = rest;
  while (String(length).length + rest !== length) length = String(length).length + rest;
  return `${length} ${key}=${value}\n`;
}

/** What comes before the content of an entry. */
export function* tarHeader(entry: TarEntry): Generator<Uint8Array, void, undefined> {
  const name = encoder.encode(entry.type === 'directory' ? `${entry.name}/` : entry.name);
  const linkName = encoder.encode(entry.linkName ?? '');
  const size = entry.size ?? 0;

  // What does not fit into the fields of the header goes into an extended one before it.
  let pax = '';
  if (name.byteLength > 100) pax += paxRecord('path', new TextDecoder().decode(name));
  if (linkName.byteLength > 100) pax += paxRecord('linkpath', entry.linkName!);
  if (size > MAX_SIZE) pax += paxRecord('size', String(size));
  if (pax) {
    const data = encoder.encode(pax);
    yield header(encoder.encode('PaxHeader'), TYPE_FLAGS.pax, { mode: 0o644, mtime: entry.mtime, size: data.byteLength }, new Uint8Array());
    yield data;
    yield tarPadding(data.byteLength);
  }
  yield header(name, TYPE_FLAGS[entry.type], { ...entry, size: Math.min(size, MAX_SIZE) }, linkName);
}
