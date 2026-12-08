// Tokens live in sessionStorage: they survive a full page reload but are
// cleared when the tab closes. Credentials (provider cookies/API keys) are
// NEVER stored client-side.
const ACCESS_KEY = "mcl:access-token";
const REFRESH_KEY = "mcl:refresh-token";

let accessToken: string | null = sessionStorage.getItem(ACCESS_KEY);
let refreshToken: string | null = sessionStorage.getItem(REFRESH_KEY);

export function setAccessToken(token: string | null): void {
  accessToken = token;
  if (token) sessionStorage.setItem(ACCESS_KEY, token);
  else sessionStorage.removeItem(ACCESS_KEY);
}

export function setRefreshToken(token: string | null): void {
  refreshToken = token;
  if (token) sessionStorage.setItem(REFRESH_KEY, token);
  else sessionStorage.removeItem(REFRESH_KEY);
}

export function getAccessToken(): string | null {
  return accessToken;
}

export function getRefreshToken(): string | null {
  return refreshToken;
}

export function clearTokens(): void {
  setAccessToken(null);
  setRefreshToken(null);
}

export function isAuthenticated(): boolean {
  return accessToken !== null;
}