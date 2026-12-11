// Minimal Streamable HTTP MCP server for E2E: initialize, tools/list,
// and tools/call for echo_text. No dependencies.
import { createServer } from "node:http";

const port = Number(process.env.FAKE_MCP_PORT || 8791);

const TOOLS = [
  {
    name: "echo_text",
    description: "Echoes the given text back.",
    inputSchema: {
      type: "object",
      required: ["text"],
      properties: { text: { type: "string" } },
    },
    outputSchema: {
      type: "object",
      properties: { echoed: { type: "string" } },
    },
  },
  {
    name: "ping_tool",
    description: "Pings the fake server.",
    inputSchema: { type: "object", properties: {} },
  },
];

function sendJson(res, status, body, sessionId) {
  const payload = JSON.stringify(body);
  res.writeHead(status, {
    "Content-Type": "application/json",
    "Content-Length": Buffer.byteLength(payload),
    ...(sessionId ? { "mcp-session-id": sessionId } : {}),
  });
  res.end(payload);
}

const MAX_BODY_BYTES = 1 << 20;
const SESSION_ID = "e2e-session-1";

const server = createServer((req, res) => {
  if (req.method !== "POST") {
    res.writeHead(405).end();
    return;
  }
  let raw = "";
  let size = 0;
  let tooLarge = false;
  req.on("data", (chunk) => {
    size += chunk.length;
    if (size > MAX_BODY_BYTES) {
      tooLarge = true;
      return;
    }
    raw += chunk;
  });
  req.on("end", () => {
    if (tooLarge) {
      sendJson(res, 413, { jsonrpc: "2.0", id: null, error: { code: -32600, message: "request too large" } });
      return;
    }
    let msg;
    try {
      msg = JSON.parse(raw || "{}");
    } catch {
      sendJson(res, 400, { jsonrpc: "2.0", id: null, error: { code: -32700, message: "parse error" } });
      return;
    }
    const { id, method, params } = msg;
    if ((method === "tools/list" || method === "tools/call") && req.headers["mcp-session-id"] !== SESSION_ID) {
      sendJson(res, 404, { jsonrpc: "2.0", id, error: { code: -32000, message: "session not found" } });
      return;
    }
    if (method === "initialize") {
      sendJson(
        res,
        200,
        {
          jsonrpc: "2.0",
          id,
          result: {
            protocolVersion: "2025-03-26",
            capabilities: { tools: {} },
            serverInfo: { name: "e2e-fake-mcp", version: "1.0.0" },
          },
        },
        SESSION_ID,
      );
      return;
    }
    if (method === "notifications/initialized") {
      res.writeHead(202).end();
      return;
    }
    if (method === "tools/list") {
      sendJson(res, 200, { jsonrpc: "2.0", id, result: { tools: TOOLS } });
      return;
    }
    if (method === "tools/call") {
      const name = params?.name;
      const args = params?.arguments ?? {};
      if (name === "echo_text") {
        sendJson(res, 200, {
          jsonrpc: "2.0",
          id,
          result: {
            content: [{ type: "text", text: `echo: ${args.text ?? ""}` }],
            structuredContent: { echoed: String(args.text ?? "") },
          },
        });
        return;
      }
      if (name === "ping_tool") {
        sendJson(res, 200, {
          jsonrpc: "2.0",
          id,
          result: { content: [{ type: "text", text: "pong" }] },
        });
        return;
      }
      sendJson(res, 200, {
        jsonrpc: "2.0",
        id,
        result: { isError: true, content: [{ type: "text", text: `unknown tool ${name}` }] },
      });
      return;
    }
    sendJson(res, 200, { jsonrpc: "2.0", id, error: { code: -32601, message: `method not found: ${method}` } });
  });
});

server.listen(port, "127.0.0.1", () => {
  console.log(`fake-mcp listening on http://127.0.0.1:${port}/mcp`);
});
