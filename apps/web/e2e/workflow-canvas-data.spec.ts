import { test, expect, type Page } from "@playwright/test";
import { login } from "./helpers";

// n8n-parity canvas data against the isolated stack: sticky notes
// (add/edit/color/drag/resize/persist/undo), pin data (from last run,
// manual JSON, unpin, engine substitution), partial execution
// (upstream reused, only start+downstream execute, clear rejection
// without upstream data), and the expression editor (autocomplete,
// preview, syntax validation blocking save).
const suffix = Date.now().toString(36);

async function apiCall(page: Page, method: string, path: string, body?: unknown) {
  return page.evaluate(
    async ({ method, path, body }) => {
      const token = sessionStorage.getItem("mcl:access-token");
      const ws = sessionStorage.getItem("mcl:workspace-id");
      const res = await fetch(`/api/v1${path}`, {
        method,
        headers: {
          "Content-Type": "application/json",
          ...(token ? { Authorization: `Bearer ${token}` } : {}),
          ...(ws ? { "X-Workspace-ID": ws } : {}),
        },
        body: body === undefined ? undefined : JSON.stringify(body),
      });
      const text = await res.text();
      let json: unknown = null;
      try { json = JSON.parse(text); } catch { /* keep null */ }
      return { status: res.status, json };
    },
    { method, path, body },
  );
}

async function seedAgent(page: Page): Promise<string> {
  const acc = await apiCall(page, "POST", "/accounts/connect", {
    provider_key: "mock",
    credential: `canvas-e2e-${suffix}`,
  });
  expect(acc.status, JSON.stringify(acc.json)).toBe(201);
  const agent = await apiCall(page, "POST", "/agents", {
    slug: `canvas-agent-${suffix}`,
    display_name: `Agent Canvas ${suffix}`,
  });
  expect(agent.status, JSON.stringify(agent.json)).toBe(201);
  const agentId = (agent.json as { id: string }).id;
  const ver = await apiCall(page, "POST", `/agents/${agentId}/versions`, {
    persona_name: "Persona Canvas",
    system_instruction: "Kamu agent uji canvas data.",
    provider_key: "mock",
  });
  expect(ver.status, JSON.stringify(ver.json)).toBe(201);
  const bind = await apiCall(page, "PUT", `/agents/${agentId}/accounts`, {
    bindings: [{ account_id: (acc.json as { id: string }).id, role: "primary" }],
  });
  expect(bind.status, JSON.stringify(bind.json)).toBe(200);
  const publish = await apiCall(page, "POST", `/agents/${agentId}/publish`, {
    version_id: (ver.json as { id: string }).id,
  });
  expect(publish.status, JSON.stringify(publish.json)).toBe(200);
  return agentId;
}

interface RunStep {
  step_key: string;
  status: string;
  attempt: number;
  data_source?: string;
  task_id?: string;
  result_summary?: string;
}

async function latestRun(page: Page, workflowId: string) {
  const res = await apiCall(page, "GET", `/workflows/${workflowId}/runs?per_page=1`);
  return (res.json as { runs: { id: string; status: string; trigger_source: string; partial_from_step_key?: string; steps: RunStep[] }[] }).runs[0];
}

async function waitRunSucceeded(page: Page, workflowId: string, runId: string) {
  await expect.poll(async () => {
    const res = await apiCall(page, "GET", `/workflow-runs/${runId}`);
    return (res.json as { status: string }).status;
  }, { timeout: 60000 }).toBe("succeeded");
  return latestRun(page, workflowId);
}

test.describe("Workflow canvas data n8n-parity", () => {
  test("sticky notes, pin data, partial execution, expression editor", async ({ page }) => {
    test.setTimeout(300_000);
    page.setDefaultTimeout(20_000);
    const consoleErrors: string[] = [];
    page.on("console", (msg) => {
      if (msg.type() === "error") consoleErrors.push(msg.text());
    });
    page.on("pageerror", (err) => consoleErrors.push(err.message));

    await login(page);
    const agentId = await seedAgent(page);

    const wf = await apiCall(page, "POST", "/workflows", {
      slug: `canvas-${suffix}`,
      name: `Workflow Canvas ${suffix}`,
      steps: [
        {
          step_key: "awal", name: "Awal", kind: "agent", agent_id: agentId,
          prompt_template: "Awal: {{input}}", depends_on: [],
          timeout_seconds: 60, max_retry: 0, on_error: "stop",
        },
        {
          step_key: "tengah", name: "Tengah", kind: "agent", agent_id: agentId,
          prompt_template: "Tengah dari {{step.awal.result}}", depends_on: ["awal"],
          timeout_seconds: 60, max_retry: 0, on_error: "stop",
        },
        {
          step_key: "akhir", name: "Akhir", kind: "agent", agent_id: agentId,
          prompt_template: "Akhir dari {{previous_result}}", depends_on: ["tengah"],
          timeout_seconds: 60, max_retry: 0, on_error: "stop",
        },
      ],
    });
    expect(wf.status, JSON.stringify(wf.json)).toBe(201);
    const workflowId = (wf.json as { id: string }).id;
    expect((await apiCall(page, "POST", `/workflows/${workflowId}/publish`, {})).status).toBe(200);
    const runRes = await apiCall(page, "POST", `/workflows/${workflowId}/runs`, {
      input: { prompt: "uji canvas data" },
    });
    expect(runRes.status, JSON.stringify(runRes.json)).toBe(201);
    await waitRunSucceeded(page, workflowId, (runRes.json as { id: string }).id);

    await page.setViewportSize({ width: 1600, height: 1100 });
    await page.goto(`/workflows/${workflowId}/builder`);
    await expect(page.getByTestId("canvas-node-awal")).toBeVisible({ timeout: 15000 });

    // --- Sticky note: add, edit text, recolor, drag, resize, persist ---
    await page.getByTestId("add-sticky-note").click();
    const note = page.locator("[data-testid^='sticky-note-']");
    await expect(note).toHaveCount(1, { timeout: 10000 });
    await note.locator("[data-note-text]").click();
    await page.keyboard.press("Control+a");
    await note.locator("[data-note-text]").pressSequentially("Catatan e2e: cek pin dan partial", { delay: 5 });
    await expect(note.locator("[data-note-text]")).toHaveValue("Catatan e2e: cek pin dan partial");
    await page.locator('[data-note-inspector-color="hijau"]').click();
    await expect(note).toHaveAttribute("data-note-color", "hijau");
    const noteBox = await note.boundingBox();
    expect(noteBox).toBeTruthy();
    // Drag by the header.
    await page.mouse.move(noteBox!.x + 60, noteBox!.y + 14);
    await page.mouse.down();
    await page.mouse.move(noteBox!.x + 160, noteBox!.y + 90, { steps: 10 });
    await page.mouse.up();
    const movedBox = await note.boundingBox();
    expect(Math.abs(movedBox!.x - noteBox!.x)).toBeGreaterThan(40);
    // Resize by the bottom-right handle.
    await page.mouse.move(movedBox!.x + movedBox!.width - 6, movedBox!.y + movedBox!.height - 6);
    await page.mouse.down();
    await page.mouse.move(movedBox!.x + movedBox!.width + 70, movedBox!.y + movedBox!.height + 50, { steps: 10 });
    await page.mouse.up();
    const resizedBox = await note.boundingBox();
    expect(resizedBox!.width).toBeGreaterThan(movedBox!.width + 30);
    // Persisted to the backend.
    await expect.poll(async () => {
      const res = await apiCall(page, "GET", `/workflows/${workflowId}`);
      const notes = (res.json as { sticky_notes: { text: string; color: string; width: number }[] }).sticky_notes;
      return JSON.stringify(notes);
    }, { timeout: 15000 }).toContain('"color":"hijau"');
    const persisted = await apiCall(page, "GET", `/workflows/${workflowId}`);
    const persistedNotes = (persisted.json as { sticky_notes: { text: string; width: number }[] }).sticky_notes;
    expect(persistedNotes).toHaveLength(1);
    expect(persistedNotes[0].text).toContain("Catatan e2e");
    expect(persistedNotes[0].width).toBeGreaterThan(280);
    // Survives reload.
    await page.reload();
    await expect(page.locator("[data-testid^='sticky-note-']")).toHaveCount(1, { timeout: 15000 });
    await expect(page.locator("[data-note-text]")).toHaveValue("Catatan e2e: cek pin dan partial");
    // Delete + undo/redo round-trip. Click the note header (its center
    // may sit under a node after the reload fit-view).
    await page.locator("[data-testid^='sticky-note-']").click({ position: { x: 40, y: 120 } });
    await page.getByTestId("note-inspector").getByRole("button", { name: "Hapus Catatan" }).click();
    await expect(page.locator("[data-testid^='sticky-note-']")).toHaveCount(0);
    await page.keyboard.press("Control+z");
    await expect(page.locator("[data-testid^='sticky-note-']")).toHaveCount(1);
    await page.keyboard.press("Control+Shift+z");
    await expect(page.locator("[data-testid^='sticky-note-']")).toHaveCount(0);
    await page.keyboard.press("Control+z");
    await expect(page.locator("[data-testid^='sticky-note-']")).toHaveCount(1);
    await expect.poll(async () => {
      const res = await apiCall(page, "GET", `/workflows/${workflowId}`);
      return (res.json as { sticky_notes: unknown[] }).sticky_notes.length;
    }, { timeout: 15000 }).toBe(1);
    // Park the note in the empty bottom area so it cannot cover nodes
    // during the remaining sections.
    const parkBox = await page.locator("[data-testid^='sticky-note-']").boundingBox();
    expect(parkBox).toBeTruthy();
    await page.mouse.move(parkBox!.x + 40, parkBox!.y + 14);
    await page.mouse.down();
    await page.mouse.move(parkBox!.x + 40, parkBox!.y + 300, { steps: 10 });
    await page.mouse.up();

    // --- Expression editor: autocomplete, preview, validation ---
    await page.getByTestId("canvas-node-tengah").click();
    const prompt = page.locator("#builder-step-prompt");
    await expect(prompt).toBeVisible();
    await prompt.click();
    await page.keyboard.press("Control+a");
    await prompt.pressSequentially("Tengah hasil: {{", { delay: 20 });
    await expect(page.getByTestId("expression-autocomplete")).toBeVisible({ timeout: 10000 });
    await page.locator('[data-expression-suggestion="step.awal.result"]').click();
    await expect(prompt).toHaveValue("Tengah hasil: {{step.awal.result}}");
    const preview = page.getByTestId("expression-preview");
    await expect(preview).toBeVisible();
    await expect(preview).toContainText("uji canvas data");
    // Invalid expression blocks save with a clear message.
    await prompt.click();
    await page.keyboard.press("End");
    await prompt.pressSequentially(" {{foo}}", { delay: 10 });
    await expect(page.locator("[data-expression-error]")).toBeVisible();
    await page.getByRole("button", { name: "Simpan Konfigurasi Node" }).click();
    await expect(page.getByText(/Node "Tengah" instruksi: Ekspresi/)).toBeVisible({ timeout: 10000 });
    // Fix it and save for real.
    await prompt.click();
    await page.keyboard.press("Control+a");
    await prompt.pressSequentially("Tengah hasil: {{step.awal.result}}", { delay: 5 });
    await page.getByRole("button", { name: "Simpan Konfigurasi Node" }).click();
    await expect(page.getByText("Konfigurasi node disimpan.")).toBeVisible({ timeout: 15000 });

    // --- Pin data: from last run, engine substitution, manual, unpin ---
    await page.getByTestId("canvas-node-awal").click();
    await page.locator('[data-inspector-tab="data"]').click();
    await expect(page.getByTestId("pin-panel")).toBeVisible();
    await page.getByTestId("pin-from-last-run").click();
    await expect(page.getByTestId("pin-active-badge")).toBeVisible({ timeout: 15000 });
    await expect(page.getByTestId("canvas-node-awal").locator("[data-node-pinned]")).toBeVisible();
    await expect.poll(async () => {
      const res = await apiCall(page, "GET", `/workflows/${workflowId}`);
      const pins = (res.json as { pinned_data: { step_key: string; source: string }[] }).pinned_data;
      return pins.length === 1 && pins[0].step_key === "awal" && pins[0].source === "last_run";
    }, { timeout: 15000 }).toBe(true);

    // Execute: awal must be substituted by pin data, not executed.
    await page.getByRole("button", { name: /Execute Workflow/ }).click();
    await expect(page.getByText(/Workflow dijalankan/)).toBeVisible({ timeout: 15000 });
    const pinnedRun = await latestRun(page, workflowId);
    const pinnedFinal = await waitRunSucceeded(page, workflowId, pinnedRun.id);
    const awalPinned = pinnedFinal.steps.find((st) => st.step_key === "awal");
    expect(awalPinned?.data_source).toBe("pinned");
    expect(awalPinned?.attempt).toBe(0);
    expect(awalPinned?.task_id).toBeUndefined();
    const tengahRan = pinnedFinal.steps.find((st) => st.step_key === "tengah");
    expect(tengahRan?.data_source).toBeUndefined();
    expect(tengahRan?.attempt).toBeGreaterThanOrEqual(1);

    // Manual JSON pin replaces it; unpin clears it.
    await page.getByTestId("pin-data-input").fill(JSON.stringify({ judul: "Pin Manual E2E" }));
    await page.getByTestId("pin-manual").click();
    await expect(page.getByTestId("pin-active-badge")).toContainText("manual", { timeout: 15000 });
    await page.getByTestId("unpin").click();
    await expect(page.getByTestId("pin-active-badge")).toHaveCount(0, { timeout: 15000 });
    await expect.poll(async () => {
      const res = await apiCall(page, "GET", `/workflows/${workflowId}`);
      return (res.json as { pinned_data: unknown[] }).pinned_data.length;
    }, { timeout: 15000 }).toBe(0);

    // --- Partial execution from tengah: awal reused, rest executes ---
    await page.getByTestId("canvas-node-tengah").click();
    await page.getByTestId("partial-run-node").click();
    await expect(page.getByText(/Partial execution dari node "tengah"/)).toBeVisible({ timeout: 15000 });
    const partialRun = await latestRun(page, workflowId);
    expect(partialRun.trigger_source).toBe("partial");
    expect(partialRun.partial_from_step_key).toBe("tengah");
    const partialFinal = await waitRunSucceeded(page, workflowId, partialRun.id);
    const awalReused = partialFinal.steps.find((st) => st.step_key === "awal");
    expect(awalReused?.data_source).toBe("reused");
    expect(awalReused?.attempt).toBe(0);
    expect(awalReused?.task_id).toBeUndefined();
    for (const key of ["tengah", "akhir"]) {
      const st = partialFinal.steps.find((item) => item.step_key === key);
      expect(st?.status, key).toBe("succeeded");
      expect(st?.data_source, key).toBeUndefined();
      expect(st?.attempt, key).toBeGreaterThanOrEqual(1);
      expect(st?.task_id, key).toBeTruthy();
    }
    // UI badge on the reused node.
    await page.reload();
    await expect(page.getByTestId("canvas-node-awal")).toBeVisible({ timeout: 15000 });
    await expect(
      page.getByTestId("canvas-node-awal").locator('[data-node-data-source="reused"]'),
    ).toBeVisible({ timeout: 10000 });

    // --- Partial without upstream data: clear rejection ---
    const bare = await apiCall(page, "POST", "/workflows", {
      slug: `canvas-bare-${suffix}`,
      name: `Workflow Bare ${suffix}`,
      steps: [
        {
          step_key: "sumber", name: "Sumber", kind: "agent", agent_id: agentId,
          prompt_template: "Sumber", depends_on: [],
          timeout_seconds: 60, max_retry: 0, on_error: "stop",
        },
        {
          step_key: "olah", name: "Olah", kind: "agent", agent_id: agentId,
          prompt_template: "Olah {{step.sumber.result}}", depends_on: ["sumber"],
          timeout_seconds: 60, max_retry: 0, on_error: "stop",
        },
      ],
    });
    expect(bare.status, JSON.stringify(bare.json)).toBe(201);
    await page.goto(`/workflows/${(bare.json as { id: string }).id}/builder`);
    await expect(page.getByTestId("canvas-node-olah")).toBeVisible({ timeout: 15000 });
    await page.getByTestId("canvas-node-olah").click();
    await page.getByTestId("partial-run-node").click();
    await expect(page.getByText(/belum punya data pin/)).toBeVisible({ timeout: 15000 });

    // The intentional 422 above is the only tolerated console noise.
    const unexpected = consoleErrors.filter(
      (msg) => !msg.includes("Failed to load resource") || !msg.includes("422"),
    );
    expect(unexpected, unexpected.join("\n")).toEqual([]);
  });
});
