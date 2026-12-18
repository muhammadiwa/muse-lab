import { defineConfig } from "@playwright/test";

// E2E runs against an ISOLATED stack: a dedicated API on :8081 backed by the
// `muse_lab_test` database and a dedicated Vite dev server on :5174 proxying
// to it. This keeps the developer database (`muse_lab`) untouched.
export default defineConfig({
  testDir: "./e2e",
  timeout: 30_000,
  fullyParallel: false,
  workers: 1,
  reporter: [["list"]],
  use: {
    baseURL: "http://localhost:5174",
    headless: true,
  },
  webServer: [
    {
      command: "go run ./services/api",
      cwd: "../../",
      env: {
        GOTOOLCHAIN: "local",
        APP_ENV: "test",
        HTTP_ADDR: ":8081",
        LOG_LEVEL: "error",
        DATABASE_URL: "postgres://postgres:postgres@localhost:5432/muse_lab_test?sslmode=disable",
        AUTH_ISSUER: "muse-creative-lab",
        AUTH_SECRET: "0123456789abcdef0123456789abcdef0123456",
        CORS_ALLOWED_ORIGINS: "http://localhost:5174",
        FILE_STORAGE_BACKEND: "local",
        FILE_STORAGE_DIR: ".gotmp/e2e-files",
        // M8-C e2e: local IP echo started by m8-egress.spec.ts.
        EGRESS_TEST_URL: "http://127.0.0.1:18792/ip",
      },
      url: "http://localhost:8081/readyz",
      reuseExistingServer: false,
      timeout: 120_000,
    },
    {
      command: "npm run dev",
      env: {
        VITE_PORT: "5174",
        API_PROXY_TARGET: "http://localhost:8081",
      },
      url: "http://localhost:5174",
      reuseExistingServer: false,
      timeout: 60_000,
    },
  ],
});