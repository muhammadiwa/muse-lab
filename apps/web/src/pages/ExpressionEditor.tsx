import { useMemo, useRef, useState } from "react";
import { Braces } from "lucide-react";

// Expression editor (n8n-style) for workflow templates: prompt
// templates, condition values, and MCP argument / payload mapping
// values. Supports {{input}}, {{previous_result}},
// {{step.<key>.result}} and JSON field access into run input, pinned
// data, or the latest run results, with autocomplete, a live preview
// against real sample data, and save-time syntax validation mirroring
// the backend rules in workflow_expression.go.

export interface ExpressionSample {
  /** Run input object (latest run, or a placeholder example). */
  input: Record<string, unknown>;
  /** Result text per step key (pinned data wins over latest run). */
  stepResults: Record<string, string>;
  /** Result text of the step before the edited one, when known. */
  previousResult?: string;
}

export interface ExpressionContext {
  stepKeys: string[];
  sample: ExpressionSample;
}

const EXPRESSION_PATH_RE =
  /^(input|previous_result|step\.[a-z0-9]([a-z0-9_-]*[a-z0-9])?\.result)(\.[A-Za-z_][A-Za-z0-9_]*|\[[0-9]+\])*$/;

/** validateExpressionTemplate mirrors the backend syntax rules. */
export function validateExpressionTemplate(template: string): string[] {
  const errors: string[] = [];
  let rest = template;
  for (;;) {
    const open = rest.indexOf("{{");
    if (open < 0) break;
    rest = rest.slice(open + 2);
    const close = rest.indexOf("}}");
    if (close < 0) {
      errors.push('Ekspresi tidak ditutup: ada "{{" tanpa "}}" penutup.');
      break;
    }
    const expr = rest.slice(0, close).trim();
    if (expr === "") {
      errors.push('Ekspresi kosong "{{}}" tidak valid.');
    } else if (!EXPRESSION_PATH_RE.test(expr)) {
      errors.push(
        `Ekspresi "{{${expr}}}" tidak dikenal. Pakai {{input}}, {{previous_result}}, atau {{step.<key>.result}} (boleh lanjut field JSON, mis. {{step.riset.result.judul}}).`,
      );
    }
    rest = rest.slice(close + 2);
  }
  return errors;
}

function parseJSONValue(text: string | undefined): unknown {
  if (!text) return undefined;
  const trimmed = text.trim();
  if (!trimmed.startsWith("{") && !trimmed.startsWith("[")) return undefined;
  try {
    return JSON.parse(trimmed) as unknown;
  } catch {
    return undefined;
  }
}

function traverse(value: unknown, path: string): unknown {
  let rest = path;
  let current = value;
  while (rest.length > 0) {
    if (rest.startsWith(".")) {
      rest = rest.slice(1);
      const end = rest.search(/[.[]/);
      const field = end >= 0 ? rest.slice(0, end) : rest;
      rest = end >= 0 ? rest.slice(end) : "";
      if (!current || typeof current !== "object" || Array.isArray(current)) return undefined;
      current = (current as Record<string, unknown>)[field];
    } else if (rest.startsWith("[")) {
      const end = rest.indexOf("]");
      if (end < 0) return undefined;
      const idx = Number(rest.slice(1, end));
      rest = rest.slice(end + 1);
      if (!Array.isArray(current) || idx < 0 || idx >= current.length) return undefined;
      current = current[idx];
    } else {
      return undefined;
    }
  }
  return current;
}

function formatValue(value: unknown): string {
  if (value === undefined || value === null) return "";
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  return JSON.stringify(value);
}

/** renderExpressionPreview resolves a template against sample data. */
export function renderExpressionPreview(
  template: string,
  context: ExpressionContext,
): string {
  const { input, stepResults, previousResult } = context.sample;
  const inputText =
    typeof input.prompt === "string" && input.prompt.trim() !== ""
      ? input.prompt
      : typeof input.input === "string"
        ? input.input
        : "";
  const resolve = (raw: string): string | null => {
    const expr = raw.trim();
    if (!EXPRESSION_PATH_RE.test(expr)) return null;
    if (expr === "input") return inputText;
    if (expr.startsWith("input.") || expr.startsWith("input[")) {
      return formatValue(traverse(input, expr.slice("input".length)));
    }
    if (expr === "previous_result") return previousResult ?? "";
    if (expr.startsWith("previous_result.") || expr.startsWith("previous_result[")) {
      const parsed = parseJSONValue(previousResult);
      return parsed === undefined
        ? ""
        : formatValue(traverse(parsed, expr.slice("previous_result".length)));
    }
    if (expr.startsWith("step.")) {
      const rest = expr.slice("step.".length);
      const dot = rest.indexOf(".result");
      if (dot < 0) return null;
      const key = rest.slice(0, dot);
      const path = rest.slice(dot + ".result".length);
      const result = stepResults[key];
      if (result === undefined) return "";
      if (path === "") return result;
      const parsed = parseJSONValue(result);
      return parsed === undefined ? "" : formatValue(traverse(parsed, path));
    }
    return null;
  };
  let out = "";
  let rest = template;
  for (;;) {
    const open = rest.indexOf("{{");
    if (open < 0) {
      out += rest;
      break;
    }
    const close = rest.indexOf("}}", open + 2);
    if (close < 0) {
      out += rest;
      break;
    }
    const value = resolve(rest.slice(open + 2, close));
    out += rest.slice(0, open) + (value ?? rest.slice(open, close + 2));
    rest = rest.slice(close + 2);
  }
  return out.trim();
}

interface Suggestion {
  insert: string;
  label: string;
  detail: string;
}

function fieldPaths(value: unknown, prefix: string, depth: number, out: string[]) {
  if (depth <= 0 || value === null || typeof value !== "object") return;
  if (Array.isArray(value)) {
    if (value.length > 0) fieldPaths(value[0], `${prefix}[0]`, depth - 1, out);
    return;
  }
  for (const [key, item] of Object.entries(value as Record<string, unknown>)) {
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(key)) continue;
    const path = `${prefix}.${key}`;
    out.push(path);
    fieldPaths(item, path, depth - 1, out);
  }
}

/** expressionSuggestions builds the autocomplete list from real data. */
export function expressionSuggestions(context: ExpressionContext): Suggestion[] {
  const out: Suggestion[] = [
    { insert: "input", label: "{{input}}", detail: "Input awal run (prompt)" },
    { insert: "previous_result", label: "{{previous_result}}", detail: "Hasil step sukses sebelumnya" },
  ];
  const inputFields: string[] = [];
  fieldPaths(context.sample.input, "input", 3, inputFields);
  for (const path of inputFields) {
    if (path === "input.prompt" || path === "input.input") continue;
    out.push({ insert: path, label: `{{${path}}}`, detail: "Field input run terakhir" });
  }
  const prevParsed = parseJSONValue(context.sample.previousResult);
  if (prevParsed !== undefined) {
    const fields: string[] = [];
    fieldPaths(prevParsed, "previous_result", 3, fields);
    for (const path of fields) {
      out.push({ insert: path, label: `{{${path}}}`, detail: "Field JSON hasil sebelumnya" });
    }
  }
  for (const key of context.stepKeys) {
    out.push({
      insert: `step.${key}.result`,
      label: `{{step.${key}.result}}`,
      detail: `Hasil node ${key}`,
    });
    const parsed = parseJSONValue(context.sample.stepResults[key]);
    if (parsed !== undefined) {
      const fields: string[] = [];
      fieldPaths(parsed, `step.${key}.result`, 3, fields);
      for (const path of fields) {
        out.push({ insert: path, label: `{{${path}}}`, detail: `Field JSON data ${key} (pin/run terakhir)` });
      }
    }
  }
  return out;
}

const inputCls =
  "w-full rounded-md border border-border bg-surface px-3 py-2.5 text-[13px] leading-relaxed text-text focus:border-brand-700 focus:outline-none focus:ring-2 focus:ring-brand-700/20";

/**
 * ExpressionEditor is a textarea with {{...}} autocomplete, inline
 * syntax errors, and a preview rendered against sample data.
 */
export function ExpressionEditor({
  id,
  value,
  onChange,
  context,
  rows = 4,
  placeholder,
  mono = false,
}: {
  id: string;
  value: string;
  onChange: (next: string) => void;
  context: ExpressionContext;
  rows?: number;
  placeholder?: string;
  mono?: boolean;
}) {
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const [cursor, setCursor] = useState<number | null>(null);
  const [highlight, setHighlight] = useState(0);
  const [dismissed, setDismissed] = useState(false);

  const errors = useMemo(() => validateExpressionTemplate(value), [value]);
  const hasExpression = value.includes("{{");
  const preview = useMemo(
    () => (hasExpression && errors.length === 0 ? renderExpressionPreview(value, context) : ""),
    [value, context, hasExpression, errors.length],
  );

  // Partial expression being typed: text after the last "{{" before the
  // cursor, when no "}}" closes it yet.
  const partial = useMemo(() => {
    if (cursor === null || dismissed) return null;
    const before = value.slice(0, cursor);
    const open = before.lastIndexOf("{{");
    if (open < 0) return null;
    const between = before.slice(open + 2);
    if (between.includes("}}") || between.includes("\n")) return null;
    return { open, text: between.trimStart() };
  }, [value, cursor, dismissed]);

  const suggestions = useMemo(() => {
    if (!partial) return [];
    const query = partial.text.toLowerCase();
    return expressionSuggestions(context)
      .filter((s) => query === "" || s.insert.toLowerCase().includes(query))
      .slice(0, 8);
  }, [partial, context]);

  function applySuggestion(suggestion: Suggestion) {
    if (!partial) return;
    const after = value.slice(cursor ?? value.length);
    // Drop an existing closing pair right after the cursor so the
    // inserted expression does not end up with duplicated braces.
    const tail = after.startsWith("}}") ? after.slice(2) : after;
    const finalNext = `${value.slice(0, partial.open)}{{${suggestion.insert}}}${tail}`;
    onChange(finalNext);
    setDismissed(true);
    const pos = partial.open + suggestion.insert.length + 4;
    requestAnimationFrame(() => {
      const el = textareaRef.current;
      if (el) {
        el.focus();
        el.setSelectionRange(pos, pos);
        setCursor(pos);
      }
    });
  }

  return (
    <div data-expression-editor={id}>
      <div className="relative">
      <textarea
        ref={textareaRef}
        id={id}
        value={value}
        rows={rows}
        spellCheck={false}
        placeholder={placeholder}
        onChange={(e) => {
          onChange(e.target.value);
          setCursor(e.target.selectionStart);
          setDismissed(false);
          setHighlight(0);
        }}
        onClick={(e) => setCursor(e.currentTarget.selectionStart)}
        onKeyUp={(e) => setCursor(e.currentTarget.selectionStart)}
        onBlur={() => window.setTimeout(() => setCursor(null), 150)}
        onKeyDown={(e) => {
          if (!partial || suggestions.length === 0) return;
          if (e.key === "ArrowDown") {
            e.preventDefault();
            setHighlight((h) => Math.min(h + 1, suggestions.length - 1));
          } else if (e.key === "ArrowUp") {
            e.preventDefault();
            setHighlight((h) => Math.max(h - 1, 0));
          } else if (e.key === "Enter" || e.key === "Tab") {
            e.preventDefault();
            applySuggestion(suggestions[Math.min(highlight, suggestions.length - 1)]);
          } else if (e.key === "Escape") {
            setDismissed(true);
          }
        }}
        className={`${inputCls} ${mono ? "font-mono text-[12px]" : ""} ${errors.length > 0 ? "border-danger/60" : ""}`}
      />
      {partial && suggestions.length > 0 && (
        <div
          data-testid="expression-autocomplete"
          className="absolute left-0 right-0 top-full z-30 mt-1 overflow-hidden rounded-xl border border-border bg-surface shadow-popover"
        >
          <p className="flex items-center gap-1.5 border-b border-border px-3 py-1.5 text-[10px] font-bold uppercase tracking-wide text-text-muted">
            <Braces className="h-3 w-3" /> Variabel ekspresi
          </p>
          {suggestions.map((suggestion, i) => (
            <button
              key={suggestion.insert}
              type="button"
              data-expression-suggestion={suggestion.insert}
              onMouseDown={(e) => {
                e.preventDefault();
                applySuggestion(suggestion);
              }}
              onMouseEnter={() => setHighlight(i)}
              className={`flex min-h-[44px] w-full cursor-pointer items-center justify-between gap-2 px-3 py-2 text-left ${
                i === highlight ? "bg-brand-50" : "bg-surface"
              }`}
            >
              <span className="truncate font-mono text-[12px] font-semibold text-brand-800">
                {suggestion.label}
              </span>
              <span className="shrink-0 text-[11px] text-text-muted">{suggestion.detail}</span>
            </button>
          ))}
        </div>
      )}
      </div>
      {errors.map((error) => (
        <p key={error} data-expression-error className="mt-1 text-[11px] leading-snug text-danger">
          {error}
        </p>
      ))}
      {hasExpression && errors.length === 0 && (
        <div className="mt-1.5 rounded-lg bg-surface-muted/60 px-2.5 py-2" data-testid="expression-preview">
          <p className="text-[10px] font-bold uppercase tracking-wide text-text-muted">
            Pratinjau (data pin/run terakhir)
          </p>
          <p className="mt-0.5 max-h-24 overflow-auto whitespace-pre-wrap break-words font-mono text-[11.5px] leading-relaxed text-text">
            {preview === "" ? "(kosong — belum ada data contoh untuk variabel ini)" : preview}
          </p>
        </div>
      )}
    </div>
  );
}
