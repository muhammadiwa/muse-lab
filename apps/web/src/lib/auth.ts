// In-memory token store. Credentials are intentionally NOT persisted to
// localStorage/sessionStorage (see security requirements). Refresh-token
// rotation via httpOnly cookie is planned for a later milestone.
let accessToken: string | null = null;

export function setAccessToken(token: string | null): void {
  accessToken = token;
}

export function getAccessToken(): string | null {
  return accessToken;
}

export function isAuthenticated(): boolean {
  return accessToken !== null;
}