// The access token lives in sessionStorage: it survives a full page
// reload but is cleared when the tab closes. The refresh token is NOT
// held by JavaScript at all — the API sets it as an HttpOnly cookie
// (SameSite=Lax, path /api/v1/auth) and /auth/refresh reads it from
// there. Credentials (provider cookies/API keys) are NEVER stored
// client-side.
const ACCESS_KEY = "mcl:access-token";
// Legacy key from before the HttpOnly-cookie refresh: cleared on sight
// so an old stored refresh token does not linger in the tab.
const LEGACY_REFRESH_KEY = "mcl:refresh-token";
sessionStorage.removeItem(LEGACY_REFRESH_KEY);

// Non-secret marker that a refresh cookie may exist, so a fresh visit
// without a session does not fire a doomed /auth/refresh (401 noise).
const SESSION_MARKER = "mcl:has-session";

let accessToken: string | null = sessionStorage.getItem(ACCESS_KEY);

export function setAccessToken(token: string | null): void {
  accessToken = token;
  if (token) {
    sessionStorage.setItem(ACCESS_KEY, token);
    localStorage.setItem(SESSION_MARKER, "1");
  } else {
    sessionStorage.removeItem(ACCESS_KEY);
  }
}

export function mayHaveRefreshCookie(): boolean {
  return localStorage.getItem(SESSION_MARKER) === "1";
}

export function getAccessToken(): string | null {
  return accessToken;
}

export function clearTokens(): void {
  setAccessToken(null);
  sessionStorage.removeItem(LEGACY_REFRESH_KEY);
  localStorage.removeItem(SESSION_MARKER);
}

export function isAuthenticated(): boolean {
  return accessToken !== null;
}
