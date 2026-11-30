import { execFileSync } from "node:child_process";
import {
  chmodSync,
  copyFileSync,
  existsSync,
  mkdirSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import path from "node:path";
import type { Configuration } from "electron-builder";

type AzureSignOptions = NonNullable<
  NonNullable<Configuration["win"]>["azureSignOptions"]
>;

const desktopDir = path.resolve(import.meta.dirname, "..");
const repoRoot = path.resolve(desktopDir, "..");
const outDir = path.join(desktopDir, "out");
const stageDir = path.join(desktopDir, "stage");
const binaryName =
  process.platform === "win32"
    ? "otel-desktop-viewer.exe"
    : "otel-desktop-viewer";
const stagedBinary = path.join(stageDir, binaryName);

function resolveVersion(): string {
  const fromEnv =
    process.env["OTEL_DESKTOP_VERSION"]?.trim() ||
    process.env["GITHUB_REF_NAME"]?.trim() ||
    "";
  const stripped = fromEnv.replace(/^v/, "");
  if (/^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/.test(stripped)) {
    return stripped;
  }
  return "0.0.0";
}

function verifyPublicGoDependencies(): void {
  const depsOutput = execFileSync("go", ["list", "-tags=", "-deps", "."], {
    cwd: repoRoot,
    env: { ...process.env, EVALS: "0" },
    encoding: "utf8",
  });
  const forbidden =
    /\/internal\/(?:evaldecode|store\/evals|server\/evals)$|^github\.com\/open-feature\//m;
  if (forbidden.test(depsOutput)) {
    throw new Error(
      "Public desktop build cannot include Evals or OpenFeature Go packages.",
    );
  }
}

function stageCollectorBinary(version: string): void {
  rmSync(stageDir, { recursive: true, force: true });
  mkdirSync(stageDir, { recursive: true });

  const prebuilt = process.env["OTEL_DESKTOP_PREBUILT_BINARY"]?.trim();
  if (prebuilt) {
    const resolvedPrebuilt = path.resolve(repoRoot, prebuilt);
    if (!existsSync(resolvedPrebuilt)) {
      throw new Error(
        `OTEL_DESKTOP_PREBUILT_BINARY does not exist: ${resolvedPrebuilt}`,
      );
    }
    copyFileSync(resolvedPrebuilt, stagedBinary);
  } else {
    verifyPublicGoDependencies();
    execFileSync(
      "go",
      [
        "build",
        "-tags=",
        "-trimpath",
        "-ldflags",
        `-s -w -X main.version=${version}`,
        "-o",
        stagedBinary,
        ".",
      ],
      {
        cwd: repoRoot,
        env: { ...process.env, EVALS: "0", CGO_ENABLED: "1" },
        stdio: "inherit",
      },
    );
  }

  if (process.platform !== "win32") {
    chmodSync(stagedBinary, 0o755);
  }
}

function compileTypeScript(): void {
  const tscBin = path.join(
    desktopDir,
    "node_modules",
    "typescript",
    "bin",
    "tsc",
  );
  rmSync(outDir, { recursive: true, force: true });

  execFileSync(
    process.execPath,
    [tscBin, "-p", path.join(desktopDir, "tsconfig.json")],
    {
      cwd: desktopDir,
      stdio: "inherit",
    },
  );

  copyFileSync(
    path.join(desktopDir, "build", "icons", "512x512.png"),
    path.join(outDir, "icon.png"),
  );
}

function resolveAzureSignOptions(): AzureSignOptions | undefined {
  const publisherName = process.env["AZURE_SIGN_PUBLISHER_NAME"]?.trim();
  const enabledByLogin = process.env["AZURE_SIGN_ENABLED"]?.trim() === "1";
  const hasEnvCreds =
    Boolean(process.env["AZURE_TENANT_ID"]?.trim()) &&
    Boolean(process.env["AZURE_CLIENT_ID"]?.trim());
  if (!publisherName || (!enabledByLogin && !hasEnvCreds)) {
    return undefined;
  }
  return {
    publisherName,
    endpoint:
      process.env["AZURE_SIGN_ENDPOINT"]?.trim() ||
      "https://eus.codesigning.azure.net/",
    codeSigningAccountName:
      process.env["AZURE_SIGN_ACCOUNT_NAME"]?.trim() || "ctrlspice-signing",
    certificateProfileName:
      process.env["AZURE_SIGN_PROFILE_NAME"]?.trim() || "otel-desktop-viewer",
  };
}

function writeBuilderConfig(version: string): void {
  const azureSignOptions = resolveAzureSignOptions();
  const hasMacSigning = Boolean(process.env["CSC_LINK"]?.trim());
  const linuxArch = process.arch === "arm64" ? "arm64" : "x64";

  const winConfig: NonNullable<Configuration["win"]> = azureSignOptions
    ? {
        icon: "build/icon.ico",
        artifactName:
          "OTel-Desktop-Viewer-Setup-${version}-windows-${arch}.${ext}",
        target: [{ target: "nsis", arch: ["x64"] }],
        verifyUpdateCodeSignature: true,
        azureSignOptions,
      }
    : {
        icon: "build/icon.ico",
        artifactName:
          "OTel-Desktop-Viewer-Setup-${version}-windows-${arch}.${ext}",
        target: [{ target: "nsis", arch: ["x64"] }],
        verifyUpdateCodeSignature: false,
      };

  const config: Configuration = {
    appId: "com.ctrlspice.otel-desktop-viewer",
    productName: "OTel Desktop Viewer",
    asar: true,
    npmRebuild: false,
    toolsets: {
      appimage: "1.0.3",
    },
    extraMetadata: {
      version,
    },
    directories: {
      output: "dist",
      buildResources: "build",
    },
    files: ["out/**/*", "package.json"],
    extraResources: [
      {
        from: "stage",
        to: ".",
        filter: [binaryName],
      },
    ],
    mac: {
      category: "public.app-category.developer-tools",
      darkModeSupport: true,
      hardenedRuntime: true,
      icon: "build/icon.icns",
      identity: hasMacSigning ? undefined : null,
      notarize: hasMacSigning ? undefined : false,
      artifactName: "OTel-Desktop-Viewer-${version}-mac-${arch}.${ext}",
      target: [{ target: "dmg", arch: ["arm64"] }],
    },
    win: winConfig,
    nsis: {
      oneClick: false,
      allowToChangeInstallationDirectory: true,
    },
    linux: {
      executableName: "otel-desktop-viewer-app",
      category: "Development",
      synopsis: "OpenTelemetry Desktop Viewer",
      icon: "build/icons",
      artifactName: "OTel-Desktop-Viewer-${version}-linux-${arch}.${ext}",
      target: [{ target: "AppImage", arch: [linuxArch] }],
    },
  };

  writeFileSync(
    path.join(desktopDir, "electron-builder.json"),
    JSON.stringify(config, null, 2) + "\n",
  );
}

function main(): void {
  const version = resolveVersion();
  const skipBinary = process.argv.includes("--skip-go");
  compileTypeScript();
  if (!skipBinary) {
    stageCollectorBinary(version);
  }
  writeBuilderConfig(version);
}

main();
