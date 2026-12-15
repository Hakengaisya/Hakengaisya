// Return a category only. Never persist or echo the matched value.
export function sensitiveText(text: string): string | undefined {
  if (
    /[?&#](?:code|access_token|refresh_token|id_token|access|client_secret|api_key)=([^\s&#"'<>]+)/i.test(
      text,
    )
  )
    return "a sign-in code or access key in a link";
  if (/\bBearer[ \t]+[a-z0-9_.~+\/-]{8,}={0,2}/i.test(text)) return "a bearer token";
  if (
    /\b(?:hk[owd]_[a-z0-9]{24,}|gh[pousr]_[a-z0-9]{20,}|github_pat_[a-z0-9_]{20,}|sk-[a-z0-9_-]{20,})\b/i.test(
      text,
    )
  )
    return "an access key";
  if (
    /\b(?:api[-_]?key|client[-_]?secret|access[-_]?token|refresh[-_]?token|password|token)["']?[ \t]*[:=][ \t]*["']?[^"'\s,;<>]{8,}/i.test(
      text,
    )
  )
    return "a credential";
  if (/-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----/.test(text)) return "a private key";
  return undefined;
}
