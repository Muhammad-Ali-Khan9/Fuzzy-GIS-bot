
const SAFE_ID_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/;

export function sanitizeUrlId(raw: string | null | undefined, maxLen = 128): string | null {
  if (raw == null) return null;
  const value = raw.trim();
  if (!value || value.length > maxLen) return null;
  if (value.includes("..") || value.includes("/") || value.includes("\\") || value.includes("%")) {
    return null;
  }
  if (/[\s<>"'`{}|\\^]/.test(value)) return null;
  if (!SAFE_ID_RE.test(value)) return null;
  return value;
}

export function sanitizeParcelId(raw: string | null | undefined): string | null {
  return sanitizeUrlId(raw, 64);
}

export function sanitizeThreadId(raw: string | null | undefined): string | null {
  return sanitizeUrlId(raw, 128);
}
