import { contextBridge, ipcRenderer, type IpcRendererEvent } from "electron";

export type DesktopMenuAction = "open-settings" | "import-otlp";

const IPC_PREFIX_RE = /^Error invoking remote method '[^']+': (?:Error: )?/;

function isDesktopMenuAction(value: string): value is DesktopMenuAction {
  return value === "open-settings" || value === "import-otlp";
}

function isString(value: unknown): value is string {
  return typeof value === "string";
}

function cleanIpcError(err: Error): Error {
  return new Error(err.message.replace(IPC_PREFIX_RE, ""));
}

contextBridge.exposeInMainWorld("otelDesktop", {
  restartServer: async (): Promise<void> => {
    try {
      await ipcRenderer.invoke("otel-desktop:restart");
    } catch (err) {
      throw err instanceof Error ? cleanIpcError(err) : new Error(String(err));
    }
  },
  onMenuAction: (
    listener: (action: DesktopMenuAction) => void,
  ): (() => void) => {
    const handler = (_event: IpcRendererEvent, ...args: string[]): void => {
      const first = args[0];
      if (isString(first) && isDesktopMenuAction(first)) {
        listener(first);
      }
    };
    ipcRenderer.on("otel-desktop:menu-action", handler);
    return (): void => {
      ipcRenderer.removeListener("otel-desktop:menu-action", handler);
    };
  },
});
