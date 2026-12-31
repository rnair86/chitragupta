import { execFileSync, spawn, type ChildProcess } from 'node:child_process';
import dns from 'node:dns/promises';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { loginSession, seedResume } from './seed-resume.ts';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const frontendDir = path.resolve(__dirname, '..');
const repoRoot = path.resolve(frontendDir, '..');
const backendDir = path.join(repoRoot, 'backend');
const distIndexPath = path.join(
  backendDir,
  'internal',
  'transport',
  'http',
  'web',
  'dist',
  'index.html'
);
const placeholderMarker = '<!-- chitragupta-placeholder -->';
const defaultBaseURL = 'http://chitragupta.test:8090';
const maxLogBytes = 16 * 1024;
const shutdownGraceMs = 10_000;
// The whole run signs in from one IP, so the limit must exceed the suite's total sign-ins.
const defaultLoginRate = '600';

interface TargetEndpoint {
  origin: string;
  hostname: string;
  port: number;
}

function isLoopbackHost(hostname: string): boolean {
  const lower = hostname.toLowerCase();
  return (
    lower === 'localhost' ||
    lower.endsWith('.localhost') ||
    lower === '127.0.0.1' ||
    lower === '::1' ||
    lower === '[::1]'
  );
}

function parseBaseURL(): TargetEndpoint {
  const raw = process.env.E2E_BASE_URL?.trim() || defaultBaseURL;
  let parsed: URL;
  try {
    parsed = new URL(raw);
  } catch {
    throw new Error(`Invalid E2E_BASE_URL: ${raw}`);
  }
  if (parsed.protocol !== 'http:') {
    throw new Error(`E2E_BASE_URL must use plain http:, got ${parsed.protocol}`);
  }
  if (isLoopbackHost(parsed.hostname)) {
    throw new Error(
      `E2E_BASE_URL must use a non-localhost hostname so plain-HTTP behavior is exercised, got ${parsed.hostname}`
    );
  }
  const port = parsed.port ? Number(parsed.port) : 80;
  if (!Number.isInteger(port) || port < 1 || port > 65535) {
    throw new Error(`Invalid E2E_BASE_URL port: ${parsed.port}`);
  }
  return {
    origin: parsed.origin,
    hostname: parsed.hostname,
    port
  };
}

async function verifyHostResolves(hostname: string): Promise<void> {
  try {
    await dns.lookup(hostname);
  } catch (err) {
    throw new Error(
      `Cannot resolve E2E hostname "${hostname}" (${String(err)}). ` +
        `Map "127.0.0.1 ${hostname}" in your hosts file or set E2E_BASE_URL to a reachable non-localhost plain-HTTP origin.`,
      { cause: err }
    );
  }
}

async function verifyResolvesToLoopback(hostname: string): Promise<void> {
  const addresses = await dns.lookup(hostname, { all: true });
  if (!addresses.some(({ address }) => address === '127.0.0.1' || address === '::1')) {
    throw new Error(
      `E2E hostname "${hostname}" resolves to ${addresses.map((a) => a.address).join(', ')}, but the test server listens on 127.0.0.1 only. ` +
        `Map "127.0.0.1 ${hostname}" in your hosts file.`
    );
  }
}

interface ReadyCheckOptions {
  earlyExit?: () => string | null;
}

async function waitForReady(
  url: string,
  timeoutMs: number,
  options: ReadyCheckOptions = {}
): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let lastError: unknown;
  while (Date.now() < deadline) {
    const exitReason = options.earlyExit?.();
    if (exitReason) {
      throw new Error(`Server exited before becoming ready (${exitReason})`);
    }
    try {
      const remaining = Math.max(250, Math.min(2_000, deadline - Date.now()));
      const res = await fetch(url, { signal: AbortSignal.timeout(remaining) });
      if (res.ok) {
        const postExitReason = options.earlyExit?.();
        if (postExitReason) {
          throw new Error(
            `Spawned server exited (${postExitReason}), so ${url} was answered by another process`
          );
        }
        return;
      }
      lastError = new Error(`HTTP ${res.status}`);
    } catch (err) {
      lastError = err;
    }
    await new Promise((r) => setTimeout(r, 200));
  }
  throw new Error(`Timed out waiting for ${url}: ${String(lastError)}`);
}

function buildSPA(): void {
  if (process.platform === 'win32') {
    execFileSync(process.env.ComSpec || 'cmd.exe', ['/d', '/s', '/c', 'pnpm', 'build'], {
      cwd: frontendDir,
      stdio: 'inherit'
    });
    return;
  }
  execFileSync('pnpm', ['build'], {
    cwd: frontendDir,
    stdio: 'inherit'
  });
}

function appendTail(current: string, chunk: Buffer): string {
  const next = current + chunk.toString('utf8');
  return next.length > maxLogBytes ? next.slice(next.length - maxLogBytes) : next;
}

async function stopChild(child: ChildProcess | null): Promise<void> {
  if (!child || child.exitCode !== null || child.signalCode !== null) {
    return;
  }
  const exited = new Promise<void>((resolve) => {
    child.once('exit', () => resolve());
  });
  child.kill('SIGTERM');
  const graceful = await Promise.race([
    exited.then(() => true),
    new Promise<boolean>((resolve) => setTimeout(() => resolve(false), shutdownGraceMs))
  ]);
  if (!graceful && child.exitCode === null && child.signalCode === null) {
    child.kill('SIGKILL');
    await Promise.race([exited, new Promise<void>((resolve) => setTimeout(resolve, 2_000))]);
  }
}

function dockerResourceExists(kind: 'container' | 'volume', name: string): boolean {
  try {
    execFileSync('docker', [kind, 'inspect', name], { stdio: 'ignore' });
    return true;
  } catch {
    return false;
  }
}

function saveDockerLogs(containerName: string, logPath: string | undefined): void {
  if (!logPath || !dockerResourceExists('container', containerName)) {
    return;
  }
  fs.mkdirSync(path.dirname(logPath), { recursive: true });
  const fd = fs.openSync(logPath, 'a');
  try {
    execFileSync('docker', ['logs', containerName], {
      stdio: ['ignore', fd, fd]
    });
  } catch {
    // best-effort when saving container logs for debugging
  } finally {
    fs.closeSync(fd);
  }
}

function cleanupDocker(containerName: string, volumeName: string): void {
  const errors: string[] = [];
  if (dockerResourceExists('container', containerName)) {
    try {
      execFileSync('docker', ['rm', '-f', containerName], { stdio: 'ignore' });
    } catch (err) {
      errors.push(`remove container ${containerName}: ${String(err)}`);
    }
  }
  if (dockerResourceExists('volume', volumeName)) {
    try {
      execFileSync('docker', ['volume', 'rm', '-f', volumeName], { stdio: 'ignore' });
    } catch (err) {
      errors.push(`remove volume ${volumeName}: ${String(err)}`);
    }
  }
  if (errors.length > 0) {
    throw new Error(`Docker E2E cleanup failed: ${errors.join('; ')}`);
  }
}

// Workers inherit the environment, which is how the specs learn what was saved and reuse auth.
async function exposeSeededFixtures(baseURL: string): Promise<void> {
  const password = process.env.E2E_SEED_PASSWORD;
  if (!password) throw new Error('seed printed no password');
  const adminUsername = process.env.ADMIN_USERNAME || 'e2eadmin';
  const adminPassword = process.env.ADMIN_PASSWORD || 'e2e-test-password-123';
  const [{ resume, demoSession }, adminSession] = await Promise.all([
    seedResume(baseURL, password),
    loginSession(baseURL, adminUsername, adminPassword)
  ]);
  process.env.E2E_RESUME = JSON.stringify(resume);
  process.env.E2E_DEMO_SESSION = JSON.stringify(demoSession);
  process.env.E2E_ADMIN_SESSION = JSON.stringify(adminSession);
}

export default async function globalSetup(): Promise<() => Promise<void>> {
  const target = parseBaseURL();
  await verifyHostResolves(target.hostname);

  const baseURL = target.origin;
  const readyURL = `${baseURL}/ready`;
  const serverLogPath = process.env.E2E_SERVER_LOG?.trim() || undefined;
  process.env.E2E_BASE_URL = baseURL;

  const e2eImage = process.env.E2E_IMAGE?.trim();
  if (e2eImage) {
    // On Linux, bridge networking creates a veth pair whose delayed IPv6 DAD and link-state
    // events trigger Chromium's NetworkChangeNotifierLinux (net::ERR_NETWORK_CHANGED).
    // Host networking shares loopback directly without creating or tearing down host interfaces.
    const useHostNetwork = process.platform === 'linux';
    if (useHostNetwork) {
      await verifyResolvesToLoopback(target.hostname);
    }
    const networkArgs = useHostNetwork
      ? ['--network', 'host', '-e', `LISTEN_ADDR=127.0.0.1:${target.port}`]
      : ['-p', `${target.port}:8080`];

    const suffix = `${process.pid}-${target.port}-${Date.now()}`;
    const containerName = `chitragupta-e2e-${suffix}`;
    const volumeName = `chitragupta-e2e-data-${suffix}`;
    const onSignal = () => {
      try {
        cleanupDocker(containerName, volumeName);
      } catch {
        // best-effort on signal
      }
      process.exit(1);
    };
    process.once('SIGINT', onSignal);
    process.once('SIGTERM', onSignal);

    try {
      execFileSync('docker', ['volume', 'create', volumeName], { stdio: 'inherit' });
      execFileSync(
        'docker',
        [
          'run',
          '--rm',
          '-d',
          '--name',
          containerName,
          '-v',
          `${volumeName}:/data`,
          ...networkArgs,
          '-e',
          `APP_BASE_URL=${baseURL}`,
          '-e',
          'COOKIE_SECURE=false',
          '-e',
          `LOGIN_RATE=${process.env.LOGIN_RATE || defaultLoginRate}`,
          '-e',
          `ADMIN_USERNAME=${process.env.ADMIN_USERNAME || 'e2eadmin'}`,
          '-e',
          `ADMIN_PASSWORD=${process.env.ADMIN_PASSWORD || 'e2e-test-password-123'}`,
          e2eImage
        ],
        { stdio: 'inherit' }
      );
      await waitForReady(readyURL, 30_000);
      process.env.E2E_SEED_PASSWORD = execFileSync(
        'docker',
        ['exec', containerName, '/usr/local/bin/chitragupta', 'seed'],
        {
          encoding: 'utf8',
          stdio: ['ignore', 'pipe', 'pipe']
        }
      ).trim();
      await exposeSeededFixtures(baseURL);
    } catch (err) {
      saveDockerLogs(containerName, serverLogPath);
      try {
        execFileSync('docker', ['logs', containerName], { stdio: 'inherit' });
      } catch {
        // ignore log errors
      }
      cleanupDocker(containerName, volumeName);
      throw err;
    } finally {
      process.off('SIGINT', onSignal);
      process.off('SIGTERM', onSignal);
    }

    return async () => {
      saveDockerLogs(containerName, serverLogPath);
      cleanupDocker(containerName, volumeName);
    };
  }

  await verifyResolvesToLoopback(target.hostname);

  let savedPlaceholder: Buffer | null = null;
  if (fs.existsSync(distIndexPath)) {
    const existing = fs.readFileSync(distIndexPath);
    if (existing.includes(placeholderMarker)) {
      savedPlaceholder = existing;
    }
  }
  let placeholderRestored = false;
  const restorePlaceholder = () => {
    if (savedPlaceholder !== null && !placeholderRestored) {
      fs.writeFileSync(distIndexPath, savedPlaceholder);
      placeholderRestored = true;
    }
  };

  let tempDir: string | null = null;
  let child: ChildProcess | null = null;
  let serverLog: fs.WriteStream | null = null;
  const closeServerLog = async () => {
    if (serverLog && !serverLog.writableEnded) {
      await new Promise<void>((resolve) => serverLog!.end(resolve));
    }
  };
  const onBuildSignal = () => {
    restorePlaceholder();
    process.exit(1);
  };
  process.once('SIGINT', onBuildSignal);
  process.once('SIGTERM', onBuildSignal);

  try {
    tempDir = fs.mkdtempSync(path.join(os.tmpdir(), 'chitragupta-e2e-'));
    const binName = process.platform === 'win32' ? 'chitragupta.exe' : 'chitragupta';
    const binPath = path.join(tempDir, binName);
    const dataDir = path.join(tempDir, 'data');
    fs.mkdirSync(dataDir, { recursive: true });

    try {
      buildSPA();
      execFileSync('go', ['build', '-o', binPath, './cmd/chitragupta'], {
        cwd: backendDir,
        stdio: 'inherit'
      });
    } finally {
      // Always restore the tracked placeholder once the Go binary has embedded dist/ or on build failure.
      restorePlaceholder();
      process.off('SIGINT', onBuildSignal);
      process.off('SIGTERM', onBuildSignal);
    }

    let earlyExitReason: string | null = null;
    child = spawn(binPath, [], {
      cwd: tempDir,
      env: {
        ...process.env,
        // Loopback only: binding all interfaces from a fresh temp path makes Windows Firewall prompt on every run.
        LISTEN_ADDR: `127.0.0.1:${target.port}`,
        APP_BASE_URL: baseURL,
        COOKIE_SECURE: 'false',
        LOGIN_RATE: process.env.LOGIN_RATE || defaultLoginRate,
        DATA_DIR: dataDir,
        BUNDLED_FONTS_DIR:
          process.env.BUNDLED_FONTS_DIR || path.join(repoRoot, 'build', '.cache', 'fonts'),
        ADMIN_USERNAME: process.env.ADMIN_USERNAME || 'e2eadmin',
        ADMIN_PASSWORD: process.env.ADMIN_PASSWORD || 'e2e-test-password-123'
      },
      stdio: ['ignore', 'pipe', 'pipe']
    });
    child.once('exit', (code, signal) => {
      earlyExitReason = signal ? `signal ${signal}` : `code ${String(code)}`;
    });
    child.once('error', (err) => {
      earlyExitReason = `spawn error: ${err.message}`;
    });

    // Drain both stdout (slog request logs) and stderr so the pipe buffer never blocks HTTP keep-alive.
    if (serverLogPath) {
      fs.mkdirSync(path.dirname(serverLogPath), { recursive: true });
      serverLog = fs.createWriteStream(serverLogPath, { flags: 'a' });
    }
    let outputTail = '';
    child.stdout?.on('data', (chunk: Buffer) => {
      outputTail = appendTail(outputTail, chunk);
      serverLog?.write(chunk);
    });
    child.stderr?.on('data', (chunk: Buffer) => {
      outputTail = appendTail(outputTail, chunk);
      serverLog?.write(chunk);
    });

    try {
      await waitForReady(readyURL, 20_000, { earlyExit: () => earlyExitReason });
      process.env.E2E_SEED_PASSWORD = execFileSync(binPath, ['seed'], {
        cwd: tempDir,
        env: { ...process.env, DATA_DIR: dataDir },
        encoding: 'utf8',
        stdio: ['ignore', 'pipe', 'pipe']
      }).trim();
      await exposeSeededFixtures(baseURL);
    } catch (err) {
      throw new Error(`${String(err)}\nServer output:\n${outputTail}`, { cause: err });
    }
  } catch (err) {
    process.off('SIGINT', onBuildSignal);
    process.off('SIGTERM', onBuildSignal);
    await stopChild(child);
    await closeServerLog();
    if (tempDir) {
      fs.rmSync(tempDir, { recursive: true, force: true });
    }
    restorePlaceholder();
    throw err;
  }

  return async () => {
    await stopChild(child);
    await closeServerLog();
    if (tempDir) {
      fs.rmSync(tempDir, { recursive: true, force: true });
    }
  };
}
