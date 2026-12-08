// Access token is kept in sessionStorage so a full page reload does not log
// the user out. sessionStorage is cleared when the tab closes; the refresh
// token remains in-memory only (rotation via httpOnly cookie is planned for
// a later milestone). Credentials (cookies/API keys) are NEVER stored here.
const STORAGE_KEY = "mcl:access-token";

let accessToken: string | null = sessionStorage.getItem(STORAGE_KEY);

export function setAccessToken(token: string | null): void {
  accessToken = token;
  if (token) {
    sessionStorage.setItem(STORAGE_KEY, token);
  } else {
    sessionStorage.removeItem(STORAGE_KEY);
  }
}

export function getAccessToken(): string | null {
  return accessToken;
}

export function isAuthenticated(): boolean {
  return accessToken !== null;
}