const TAG_RE = /<\/?[a-zA-Z][^>]*>/g;
const CONTROL_RE = /[\u0000-\u0008\u000B\u000C\u000E-\u001F\u007F\u2028\u2029]/g;
const DANGEROUS_SCHEME_RE = /(?:javascript|vbscript|data)\s*:/gi;

export function sanitizeText(raw: unknown, maxLen = 4000): string {
  if (raw == null) return "";
  let text = typeof raw === "string" ? raw : String(raw);
  // Decode one common entity pass so &lt;script&gt; cannot reappear as tags after a later decode.
  text = text
    .replace(/&lt;/gi, "<")
    .replace(/&gt;/gi, ">")
    .replace(/&quot;/gi, '"')
    .replace(/&#0*39;/gi, "'")
    .replace(/&amp;/gi, "&");
  text = text.replace(TAG_RE, "");
  text = text.replace(DANGEROUS_SCHEME_RE, "");
  text = text.replace(CONTROL_RE, "");
  text = text.replace(/\s+/g, " ").trim();
  if (text.length > maxLen) {
    return `${text.slice(0, Math.max(0, maxLen - 1))}…`;
  }
  return text;
}

export function sanitizeTextSoft(raw: unknown, maxLen = 4000): string {
  /** Keep newlines for multi-sentence fields; still strip tags. */
  if (raw == null) return "";
  let text = typeof raw === "string" ? raw : String(raw);
  text = text
    .replace(/&lt;/gi, "<")
    .replace(/&gt;/gi, ">")
    .replace(/&quot;/gi, '"')
    .replace(/&#0*39;/gi, "'")
    .replace(/&amp;/gi, "&");
  text = text.replace(TAG_RE, "");
  text = text.replace(DANGEROUS_SCHEME_RE, "");
  text = text.replace(CONTROL_RE, "");
  text = text.replace(/[ \t]+\n/g, "\n").replace(/\n{3,}/g, "\n\n").trim();
  if (text.length > maxLen) {
    return `${text.slice(0, Math.max(0, maxLen - 1))}…`;
  }
  return text;
}

const MODEL_ID_RE = /^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$/;

export function sanitizeModelId(raw: unknown): string | null {
  if (typeof raw !== "string") return null;
  const value = raw.trim();
  if (!value || value.length > 128) return null;
  if (value.includes("..") || value.includes("\\") || value.includes("<") || value.includes(">")) {
    return null;
  }
  if (!MODEL_ID_RE.test(value)) return null;
  return value;
}
