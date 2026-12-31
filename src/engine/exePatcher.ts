const MAGIC_STR = 'VIALGUARD_CFG_V1'; // 16 bytes
const FOOTER_STR = 'VGCFGEND'; // 8 bytes
const MAX_PAYLOAD_BYTES = 256 * 1024;

const encoder = new TextEncoder();
const decoder = new TextDecoder();

const MAGIC_BYTES = encoder.encode(MAGIC_STR);
const FOOTER_BYTES = encoder.encode(FOOTER_STR);

function bytesEqual(a: Uint8Array, offsetA: number, b: Uint8Array): boolean {
  if (offsetA < 0 || offsetA + b.length > a.length) return false;
  for (let i = 0; i < b.length; i++) {
    if (a[offsetA + i] !== b[i]) return false;
  }
  return true;
}

function readUint32BE(buf: Uint8Array, offset: number): number {
  return (
    ((buf[offset] << 24) |
      (buf[offset + 1] << 16) |
      (buf[offset + 2] << 8) |
      buf[offset + 3]) >>>
    0
  );
}

function writeUint32BE(buf: Uint8Array, offset: number, val: number): void {
  buf[offset] = (val >>> 24) & 0xff;
  buf[offset + 1] = (val >>> 16) & 0xff;
  buf[offset + 2] = (val >>> 8) & 0xff;
  buf[offset + 3] = val & 0xff;
}

/**
 * Strips any existing VialGuard config trailer from a PE executable byte array.
 */
export function stripEmbeddedConfigTrailer(exeBytes: Uint8Array): Uint8Array {
  const minTrailerLen = MAGIC_BYTES.length + 4 + 4 + FOOTER_BYTES.length;
  if (exeBytes.length < minTrailerLen) return exeBytes;
  if (!bytesEqual(exeBytes, exeBytes.length - FOOTER_BYTES.length, FOOTER_BYTES)) {
    return exeBytes;
  }

  const lenOffset = exeBytes.length - FOOTER_BYTES.length - 4;
  const payloadLen = readUint32BE(exeBytes, lenOffset);
  if (payloadLen === 0 || payloadLen > MAX_PAYLOAD_BYTES) return exeBytes;

  const payloadStart = lenOffset - payloadLen;
  const headerStart = payloadStart - 4 - MAGIC_BYTES.length;
  if (headerStart < 0) return exeBytes;
  if (!bytesEqual(exeBytes, headerStart, MAGIC_BYTES)) return exeBytes;

  const headerLen = readUint32BE(exeBytes, headerStart + MAGIC_BYTES.length);
  if (headerLen !== payloadLen) return exeBytes;

  return exeBytes.subarray(0, headerStart);
}

/**
 * Appends live user configuration as a safe PE overlay trailer that VialGuard.exe
 * automatically reads on startup (Windows ignores overlay bytes after PE sections).
 */
export function embedConfigIntoExe(
  exeBytes: Uint8Array,
  configPayload: Record<string, unknown>
): Uint8Array<ArrayBuffer> {
  const baseExe = stripEmbeddedConfigTrailer(exeBytes);
  const jsonBytes = encoder.encode(JSON.stringify(configPayload));
  if (jsonBytes.length > MAX_PAYLOAD_BYTES) {
    throw new Error('Config payload exceeds maximum embedded size');
  }

  const totalLen =
    baseExe.length + MAGIC_BYTES.length + 4 + jsonBytes.length + 4 + FOOTER_BYTES.length;
  const out = new Uint8Array(new ArrayBuffer(totalLen));

  let offset = 0;
  out.set(baseExe, offset);
  offset += baseExe.length;

  out.set(MAGIC_BYTES, offset);
  offset += MAGIC_BYTES.length;

  writeUint32BE(out, offset, jsonBytes.length);
  offset += 4;

  out.set(jsonBytes, offset);
  offset += jsonBytes.length;

  writeUint32BE(out, offset, jsonBytes.length);
  offset += 4;

  out.set(FOOTER_BYTES, offset);
  return out;
}

/**
 * Reads back an embedded config trailer from a patched VialGuard.exe buffer.
 */
export function extractEmbeddedConfigFromExe(exeBytes: Uint8Array): Record<string, unknown> | null {
  const minTrailerLen = MAGIC_BYTES.length + 4 + 4 + FOOTER_BYTES.length;
  if (exeBytes.length < minTrailerLen) return null;
  if (!bytesEqual(exeBytes, exeBytes.length - FOOTER_BYTES.length, FOOTER_BYTES)) {
    return null;
  }

  const lenOffset = exeBytes.length - FOOTER_BYTES.length - 4;
  const payloadLen = readUint32BE(exeBytes, lenOffset);
  if (payloadLen === 0 || payloadLen > MAX_PAYLOAD_BYTES) return null;

  const payloadStart = lenOffset - payloadLen;
  const headerStart = payloadStart - 4 - MAGIC_BYTES.length;
  if (headerStart < 0) return null;
  if (!bytesEqual(exeBytes, headerStart, MAGIC_BYTES)) return null;

  const headerLen = readUint32BE(exeBytes, headerStart + MAGIC_BYTES.length);
  if (headerLen !== payloadLen) return null;

  try {
    const jsonStr = decoder.decode(exeBytes.subarray(payloadStart, lenOffset));
    return JSON.parse(jsonStr) as Record<string, unknown>;
  } catch {
    return null;
  }
}

/**
 * Quick check that fetched bytes are a valid Windows PE executable ("MZ" header).
 */
export function isWindowsPeExecutable(bytes: Uint8Array): boolean {
  return bytes.length >= 64 && bytes[0] === 0x4d && bytes[1] === 0x5a;
}
