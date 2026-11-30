import {
  app,
  BrowserWindow,
  dialog,
  ipcMain,
  Menu,
  shell,
  type IpcMainInvokeEvent,
  type MenuItemConstructorOptions,
} from "electron";
import { spawn, type ChildProcess } from "node:child_process";
import { once } from "node:events";
import path from "node:path";
import { createInterface } from "node:readline";
import { buildCollectorArgs } from "./cli-args.js";
import {
  parsePortInUseLine,
  parseViewerReadyLine,
  type ViewerReadyInfo,
} from "./ready-line.js";

const APP_NAME = "OTel Desktop Viewer";
const STARTUP_TIMEOUT_MS = 30_000;
const SHUTDOWN_TIMEOUT_MS = 5_000;
const FEATURES_TIMEOUT_MS = 5_000;
const HEADLESS_MODE = process.env["OTEL_DESKTOP_HEADLESS"] === "1";

type RunningCollector = {
  child: ChildProcess;
  ready: ViewerReadyInfo;
  stopping: boolean;
};

let activeCollector: RunningCollector | null = null;
let activeOrigin: string | null = null;
let mainWindow: BrowserWindow | null = null;
let quitting = false;
let restartInFlight: Promise<void> | null = null;
let resolvedBinaryPath = "";
let resolvedCollectorArgs: string[] = [];

type FeaturesPayload = {
  evals?: {
    enabled?: boolean;
  };
};

function isFeaturesPayload(value: unknown): value is FeaturesPayload {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isExternalHttpUrl(
  rawUrl: string,
  allowedOrigin: string | null,
): boolean {
  try {
    const parsed = new URL(rawUrl);
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
      return false;
    }
    return parsed.origin !== allowedOrigin;
  } catch {
    return false;
  }
}

function sameOrigin(rawUrl: string, expectedOrigin: string | null): boolean {
  if (!expectedOrigin) {
    return false;
  }
  try {
    return new URL(rawUrl).origin === expectedOrigin;
  } catch {
    return false;
  }
}

function resolveBinaryPath(): string {
  const override = process.env["OTEL_DESKTOP_VIEWER_BIN"]?.trim();
  if (override) {
    return path.resolve(override);
  }
  const binaryName =
    process.platform === "win32"
      ? "otel-desktop-viewer.exe"
      : "otel-desktop-viewer";
  if (app.isPackaged) {
    return path.join(process.resourcesPath, binaryName);
  }
  return path.resolve(import.meta.dirname, "..", "..", binaryName);
}

function resolvePreloadPath(): string {
  return path.join(import.meta.dirname, "preload.cjs");
}

function resolveLinuxWindowIcon(): string | undefined {
  if (process.platform !== "linux") {
    return undefined;
  }
  return path.join(import.meta.dirname, "icon.png");
}

function failAndQuit(message: string): void {
  if (quitting) {
    return;
  }
  dialog.showErrorBox(APP_NAME, message);
  app.quit();
}

async function verifyPublicFeatures(origin: string): Promise<void> {
  const response = await fetch(`${origin}/api/features`, {
    signal: AbortSignal.timeout(FEATURES_TIMEOUT_MS),
    redirect: "error",
  });
  if (!response.ok) {
    throw new Error(
      `Viewer features endpoint returned HTTP ${response.status}.`,
    );
  }
  const body: unknown = await response.json();
  if (!isFeaturesPayload(body) || body.evals?.enabled !== false) {
    throw new Error(
      "The bundled viewer did not report the expected public Evals-off build.",
    );
  }
}

function openOrFocusWindow(): BrowserWindow | null {
  if (!activeOrigin || quitting) {
    return null;
  }
  if (mainWindow && !mainWindow.isDestroyed()) {
    if (!HEADLESS_MODE) {
      if (mainWindow.isMinimized()) {
        mainWindow.restore();
      }
      mainWindow.show();
      mainWindow.focus();
    }
    return mainWindow;
  }

  const win = new BrowserWindow({
    title: APP_NAME,
    width: 1280,
    height: 840,
    show: !HEADLESS_MODE,
    icon: resolveLinuxWindowIcon(),
    webPreferences: {
      preload: resolvePreloadPath(),
      sandbox: true,
      contextIsolation: true,
      nodeIntegration: false,
    },
  });
  mainWindow = win;

  win.webContents.setWindowOpenHandler(({ url }) => {
    if (isExternalHttpUrl(url, activeOrigin)) {
      void shell.openExternal(url);
    }
    return { action: "deny" };
  });

  win.webContents.on("will-navigate", (event, url) => {
    if (!sameOrigin(url, activeOrigin)) {
      event.preventDefault();
      if (isExternalHttpUrl(url, activeOrigin)) {
        void shell.openExternal(url);
      }
    }
  });

  win.on("closed", () => {
    if (mainWindow === win) {
      mainWindow = null;
    }
  });

  const targetUrl = activeCollector?.ready.url ?? activeOrigin;
  win.loadURL(targetUrl).catch(() => {
    if (mainWindow === win && !quitting && !restartInFlight) {
      failAndQuit("Could not open the local viewer window.");
    }
  });

  return win;
}

async function sendMenuAction(
  action: "open-settings" | "import-otlp",
): Promise<void> {
  const existing = mainWindow && !mainWindow.isDestroyed() ? mainWindow : null;
  const win = openOrFocusWindow();
  if (!win) {
    return;
  }
  if (!existing || win.webContents.isLoadingMainFrame()) {
    await new Promise<void>((resolve) => {
      win.webContents.once("did-finish-load", () => resolve());
    });
  }
  if (
    !win.isDestroyed() &&
    sameOrigin(win.webContents.getURL(), activeOrigin)
  ) {
    win.webContents.send("otel-desktop:menu-action", action);
  }
}

async function stopCollector(instance: RunningCollector): Promise<void> {
  instance.stopping = true;
  const { child } = instance;
  if (child.exitCode !== null || child.signalCode !== null) {
    return;
  }

  const exitPromise = once(child, "exit");
  child.kill("SIGTERM");

  const killTimer = setTimeout(() => {
    if (child.exitCode === null && child.signalCode === null) {
      child.kill("SIGKILL");
    }
  }, SHUTDOWN_TIMEOUT_MS);

  try {
    await exitPromise;
  } finally {
    clearTimeout(killTimer);
  }
}

async function startCollector(
  binaryPath: string,
  args: ReadonlyArray<string>,
): Promise<RunningCollector> {
  return await new Promise<RunningCollector>((resolve, reject) => {
    const child = spawn(binaryPath, [...args], {
      stdio: ["ignore", "ignore", "pipe"],
      windowsHide: true,
    });

    const instance: RunningCollector = {
      child,
      ready: { url: "", origin: "" },
      stopping: false,
    };

    let settled = false;
    let busyPort: number | null = null;
    const recentLines: string[] = [];

    const startupTimer = setTimeout(() => {
      if (settled) {
        return;
      }
      settled = true;
      void stopCollector(instance);
      reject(new Error("Timed out waiting for the bundled viewer to start."));
    }, STARTUP_TIMEOUT_MS);

    const finishReject = (err: Error): void => {
      if (settled) {
        return;
      }
      settled = true;
      clearTimeout(startupTimer);
      void stopCollector(instance);
      reject(err);
    };

    if (child.stderr) {
      const rl = createInterface({ input: child.stderr });
      rl.on("line", (line) => {
        if (recentLines.length >= 15) {
          recentLines.shift();
        }
        recentLines.push(line);

        const conflict = parsePortInUseLine(line);
        if (conflict !== null) {
          busyPort = conflict;
        }

        if (settled || instance.stopping || quitting) {
          return;
        }

        const readyInfo = parseViewerReadyLine(line);
        if (!readyInfo) {
          return;
        }

        void (async (): Promise<void> => {
          try {
            await verifyPublicFeatures(readyInfo.origin);
            if (settled || instance.stopping || quitting) {
              return;
            }
            settled = true;
            clearTimeout(startupTimer);
            instance.ready = readyInfo;
            resolve(instance);
          } catch (err: unknown) {
            finishReject(err instanceof Error ? err : new Error(String(err)));
          }
        })();
      });
    }

    child.once("error", () => {
      finishReject(
        new Error(
          "Could not start the bundled otel-desktop-viewer executable.",
        ),
      );
    });

    child.once("exit", (code, signal) => {
      if (!settled) {
        const detail =
          busyPort !== null
            ? `Port ${busyPort} is already in use.`
            : recentLines.at(-1)?.trim() ||
              `The bundled viewer exited before becoming ready (code ${code ?? "null"}, signal ${signal ?? "null"}).`;
        finishReject(new Error(detail));
        return;
      }

      if (activeCollector === instance) {
        activeCollector = null;
        activeOrigin = null;
      }

      if (!instance.stopping && !quitting) {
        const detail =
          busyPort !== null
            ? `Port ${busyPort} is already in use.`
            : "The bundled viewer stopped unexpectedly.";
        failAndQuit(detail);
      }
    });
  });
}

async function restartViewer(): Promise<void> {
  if (quitting) {
    return;
  }
  if (restartInFlight) {
    return await restartInFlight;
  }

  const run = (async (): Promise<void> => {
    const previousOrigin = activeOrigin;
    const current = activeCollector;
    if (current) {
      activeCollector = null;
      activeOrigin = null;
      await stopCollector(current);
    }

    const started = await startCollector(
      resolvedBinaryPath,
      resolvedCollectorArgs,
    );
    activeCollector = started;
    activeOrigin = started.ready.origin;

    if (
      mainWindow &&
      !mainWindow.isDestroyed() &&
      previousOrigin !== started.ready.origin
    ) {
      let nextUrl = started.ready.url;
      try {
        const currentUrl = new URL(mainWindow.webContents.getURL());
        nextUrl = new URL(
          currentUrl.pathname + currentUrl.search + currentUrl.hash,
          started.ready.origin,
        ).toString();
      } catch {
        // Keep started.ready.url if the previous URL was blank or invalid.
      }
      await mainWindow.loadURL(nextUrl);
    }
  })();

  restartInFlight = run;
  try {
    await run;
  } finally {
    if (restartInFlight === run) {
      restartInFlight = null;
    }
  }
}

function buildMenuTemplate(): MenuItemConstructorOptions[] {
  const isMac = process.platform === "darwin";

  const settingsItem: MenuItemConstructorOptions = {
    id: "open-settings",
    label: isMac ? "Settings…" : "Settings…",
    accelerator: "CmdOrCtrl+,",
    click: () => {
      void sendMenuAction("open-settings");
    },
  };

  const importItem: MenuItemConstructorOptions = {
    id: "import-otlp",
    label: "Import OTLP…",
    accelerator: "CmdOrCtrl+O",
    click: () => {
      void sendMenuAction("import-otlp");
    },
  };

  const restartItem: MenuItemConstructorOptions = {
    id: "restart-viewer",
    label: "Restart Viewer",
    click: () => {
      restartViewer().catch((err) => {
        const message = err instanceof Error ? err.message : String(err);
        dialog.showErrorBox(APP_NAME, message);
        if (!activeCollector) {
          app.quit();
        }
      });
    },
  };

  const template: MenuItemConstructorOptions[] = [];

  if (isMac) {
    template.push({
      label: APP_NAME,
      submenu: [
        { role: "about" },
        { type: "separator" },
        settingsItem,
        { type: "separator" },
        { role: "services" },
        { type: "separator" },
        { role: "hide" },
        { role: "hideOthers" },
        { role: "unhide" },
        { type: "separator" },
        { role: "quit" },
      ],
    });
  }

  template.push({
    label: "File",
    submenu: isMac
      ? [importItem, restartItem, { type: "separator" }, { role: "close" }]
      : [
          importItem,
          settingsItem,
          restartItem,
          { type: "separator" },
          { role: "quit" },
        ],
  });

  template.push({ role: "editMenu" });
  template.push({
    label: "View",
    submenu: [
      { role: "resetZoom" },
      { role: "zoomIn" },
      { role: "zoomOut" },
      { type: "separator" },
      { role: "togglefullscreen" },
    ],
  });
  template.push({ role: "windowMenu" });

  return template;
}

ipcMain.handle("otel-desktop:restart", async (event: IpcMainInvokeEvent) => {
  const senderUrl = event.senderFrame?.url ?? "";
  if (!sameOrigin(senderUrl, activeOrigin)) {
    throw new Error("Unauthorized restart request.");
  }
  await restartViewer();
});

app.on("before-quit", (event) => {
  const current = activeCollector;
  if (!current) {
    quitting = true;
    return;
  }
  event.preventDefault();
  if (quitting) {
    return;
  }
  quitting = true;
  activeCollector = null;
  activeOrigin = null;
  void stopCollector(current).finally(() => {
    app.quit();
  });
});

app.on("window-all-closed", () => {
  if (process.platform !== "darwin") {
    app.quit();
  }
});

app.on("activate", () => {
  openOrFocusWindow();
});

app.on("second-instance", () => {
  openOrFocusWindow();
});

if (!app.requestSingleInstanceLock()) {
  app.quit();
} else {
  app
    .whenReady()
    .then(async () => {
      app.setName(APP_NAME);
      if (HEADLESS_MODE) {
        app.dock?.hide();
      }
      Menu.setApplicationMenu(Menu.buildFromTemplate(buildMenuTemplate()));

      const rawArgs = app.isPackaged
        ? process.argv.slice(1)
        : process.argv.slice(2);
      resolvedBinaryPath = resolveBinaryPath();
      resolvedCollectorArgs = buildCollectorArgs(rawArgs);

      const started = await startCollector(
        resolvedBinaryPath,
        resolvedCollectorArgs,
      );
      activeCollector = started;
      activeOrigin = started.ready.origin;
      openOrFocusWindow();
    })
    .catch((err) => {
      const message =
        err instanceof Error ? err.message : "Could not launch the viewer.";
      failAndQuit(message);
    });
}
