import assert from "node:assert/strict";
import test from "node:test";
import { parsePortInUseLine, parseViewerReadyLine } from "../src/ready-line.ts";

test("parseViewerReadyLine parses console-encoded Zap ready lines", () => {
  const line =
    '2026-11-29T20:00:00.000-0700\tinfo\tduckdbextension/extension.go:221\tViewer ready\t{"url": "http://127.0.0.1:8123", "otlp_http_port": 14318, "otlp_grpc_port": 14317}';
  assert.deepEqual(parseViewerReadyLine(line), {
    url: "http://127.0.0.1:8123",
    origin: "http://127.0.0.1:8123",
    otlpHttpPort: 14318,
    otlpGrpcPort: 14317,
  });
});

test("parseViewerReadyLine parses JSON-encoded Zap ready lines and IPv6 origins", () => {
  const line = JSON.stringify({
    level: "info",
    msg: "Viewer ready",
    url: "http://[::1]:8000/",
    otlp_http_port: 4318,
    otlp_grpc_port: 4317,
  });
  assert.deepEqual(parseViewerReadyLine(line), {
    url: "http://[::1]:8000",
    origin: "http://[::1]:8000",
    otlpHttpPort: 4318,
    otlpGrpcPort: 4317,
  });
});

test("parseViewerReadyLine ignores unrelated lines and non-http schemes", () => {
  assert.equal(
    parseViewerReadyLine(
      "Everything is ready. Begin running and processing data.",
    ),
    null,
  );
  assert.equal(
    parseViewerReadyLine(
      '{"level":"info","msg":"Viewer ready","url":"file:///etc/passwd"}',
    ),
    null,
  );
  assert.equal(
    parseViewerReadyLine(
      '{"level":"info","msg":"Other","url":"http://localhost:8000"}',
    ),
    null,
  );
});

test("parsePortInUseLine extracts conflicting ports across Unix and Windows socket errors", () => {
  assert.equal(
    parsePortInUseLine(
      "Error: listen tcp 127.0.0.1:4318: bind: address already in use",
    ),
    4318,
  );
  assert.equal(
    parsePortInUseLine(
      "Error: listen tcp [::1]:8000: bind: address already in use",
    ),
    8000,
  );
  assert.equal(
    parsePortInUseLine(
      "Error: listen tcp 127.0.0.1:4317: bind: Only one usage of each socket address (protocol/network address/port) is normally permitted.",
    ),
    4317,
  );
  assert.equal(parsePortInUseLine("Normal startup log line"), null);
});
