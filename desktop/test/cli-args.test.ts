import assert from "node:assert/strict";
import test from "node:test";
import { buildCollectorArgs } from "../src/cli-args.ts";

test("buildCollectorArgs passes only --open-browser=false when no user flags are given", () => {
  assert.deepEqual(buildCollectorArgs([]), ["--open-browser=false"]);
});

test("buildCollectorArgs strips Electron, Chromium, and macOS LaunchServices flags", () => {
  const args = buildCollectorArgs([
    "-psn_0_123456",
    "--inspect=0",
    "--remote-debugging-port=9222",
    "--user-data-dir=/tmp/profile",
    "--user-data-dir",
    "/tmp/profile-2",
    "--no-sandbox",
    "--disable-gpu",
    "--enable-features=WaylandWindowDecorations",
    "--open-browser",
    "true",
  ]);
  assert.deepEqual(args, ["--open-browser=false"]);
});

test("buildCollectorArgs forwards explicit viewer flags in both = and space-separated forms", () => {
  const args = buildCollectorArgs([
    "--host=127.0.0.1",
    "--browser-port",
    "8123",
    "--http=14318",
    "--grpc",
    "14317",
    "--db",
    "/tmp/trace.duckdb",
    "--db-max-size=500MB",
  ]);
  assert.deepEqual(args, [
    "--open-browser=false",
    "--host=127.0.0.1",
    "--browser-port",
    "8123",
    "--http=14318",
    "--grpc",
    "14317",
    "--db",
    "/tmp/trace.duckdb",
    "--db-max-size=500MB",
  ]);
});

test("buildCollectorArgs rejects out-of-range ports and unknown flags", () => {
  assert.throws(() => buildCollectorArgs(["--browser-port=0"]), /Invalid port/);
  assert.throws(() => buildCollectorArgs(["--http", "70000"]), /Invalid port/);
  assert.throws(() => buildCollectorArgs(["--grpc", "abc"]), /Invalid port/);
  assert.throws(() => buildCollectorArgs(["--db"]), /Missing value/);
  assert.throws(
    () => buildCollectorArgs(["--unknown-flag=1"]),
    /Unsupported desktop launch flag/,
  );
});
