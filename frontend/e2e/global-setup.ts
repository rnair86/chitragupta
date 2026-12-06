import { execFileSync, spawn, type ChildProcess } from 'node:child_process';
import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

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
const maxLogBytes = 16 * 1024;

function isLinkLocalIPv4(address: string): boolean {
  return address.startsWith('169.254.');
}

function isVirtualAdapterName(name: string): boolean {
  return /(vethernet|wsl|docker|virbr|br-|tailscale|tun|tap|vmware|virtualbox|vbox)/i.test(name);
}

function pickNonLocalhostHost(): string {
  if (process.env.E2E_HOST && process.env.E2E_HOST.trim() !== '') {
    return process.env.E2E_HOST.trim();
  }
  const preferred: string[] = [];
  const fallback: string[] = [];
  const interfaces = os.networkInterfaces();
  for (const [name, entries] of Object.entries(interfaces)) {
    if (!entries) continue;
    for (const entry of entries) {
      if (entry.family !== 'IPv4' || entry.internal || !entry.address) continue;
      if (isLinkLocalIPv4(entry.address)) continue;
      if (isVirtualAdapterName(name)) {
        fallback.push(entry.address);
      } else {
        preferred.push(entry.address);
      }
    }
  }
  const chosen = preferred[0] ?? fallback[0];
  if (!chosen) {
    throw new Error(
      'Could not find a non-loopback IPv4 interface for plain-HTTP E2E testing. Set E2E_HOST explicitly.'
    );
  }
  return chosen;
}

async function allocatePort(): Promise<number> {
  return await new Promise((resolve, reject) => {
    const server = net.createServer();
    server.unref();
    server.on('error', reject);
    server.listen(0, '0.0.0.0', () => {
      const address = server.address();
      if (!address || typeof address === 'string') {
        server.close(() => reject(new Error('Failed to allocate TCP port')));
        return;
      }
      const { port } = address;
      server.close((err) => (err ? reject(err) : resolve(port)));
    });
  });
}

async function waitForReady(url: string, timeoutMs: number): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let lastError: unknown;
  while (Date.now() < deadline) {
    try {
      const res = await fetch(url);
      if (res.ok) return;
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

export default async function globalSetup(): Promise<() => Promise<void>> {
  const host = pickNonLocalhostHost();
  const port = await allocatePort();
  const baseURL = `http://${host}:${port}`;
  // Probe through the chosen non-localhost host so setup fails fast if that address is unreachable.
  const readyURL = `${baseURL}/ready`;

  process.env.E2E_BASE_URL = baseURL;

  const e2eImage = process.env.E2E_IMAGE?.trim();
  if (e2eImage) {
    const containerName = `chitragupta-e2e-${process.pid}-${port}`;
    execFileSync(
      'docker',
      [
        'run',
        '--rm',
        '-d',
        '--name',
        containerName,
        '-p',
        `${port}:8080`,
        '-e',
        `APP_BASE_URL=${baseURL}`,
        e2eImage
      ],
      { stdio: 'inherit' }
    );

    try {
      await waitForReady(readyURL, 30_000);
    } catch (err) {
      try {
        execFileSync('docker', ['logs', containerName], { stdio: 'inherit' });
      } catch {
        // ignore log errors
      }
      try {
        execFileSync('docker', ['stop', containerName], { stdio: 'ignore' });
      } catch {
        // ignore stop errors
      }
      throw err;
    }

    return async () => {
      try {
        execFileSync('docker', ['stop', containerName], { stdio: 'ignore' });
      } catch {
        // ignore stop errors
      }
    };
  }

  let savedPlaceholder: Buffer | null = null;
  if (fs.existsSync(distIndexPath)) {
    const existing = fs.readFileSync(distIndexPath);
    if (existing.includes(placeholderMarker)) {
      savedPlaceholder = existing;
    }
  }
  const restorePlaceholder = () => {
    if (savedPlaceholder !== null) {
      fs.writeFileSync(distIndexPath, savedPlaceholder);
    }
  };

  let tempDir: string | null = null;
  let child: ChildProcess | null = null;

  try {
    buildSPA();

    tempDir = fs.mkdtempSync(path.join(os.tmpdir(), 'chitragupta-e2e-'));
    const binName = process.platform === 'win32' ? 'chitragupta.exe' : 'chitragupta';
    const binPath = path.join(tempDir, binName);
    const dataDir = path.join(tempDir, 'data');
    fs.mkdirSync(dataDir, { recursive: true });

    execFileSync('go', ['build', '-o', binPath, './cmd/chitragupta'], {
      cwd: backendDir,
      stdio: 'inherit'
    });

    // Restore the tracked placeholder immediately once the Go binary has embedded dist/.
    restorePlaceholder();

    child = spawn(binPath, [], {
      cwd: tempDir,
      env: {
        ...process.env,
        LISTEN_ADDR: `:${port}`,
        APP_BASE_URL: baseURL,
        DATA_DIR: dataDir
      },
      stdio: ['ignore', 'pipe', 'pipe']
    });

    // Drain both stdout (slog request logs) and stderr so the pipe buffer never blocks HTTP keep-alive.
    let outputTail = '';
    child.stdout?.on('data', (chunk: Buffer) => {
      outputTail = appendTail(outputTail, chunk);
    });
    child.stderr?.on('data', (chunk: Buffer) => {
      outputTail = appendTail(outputTail, chunk);
    });

    try {
      await waitForReady(readyURL, 20_000);
    } catch (err) {
      throw new Error(`${String(err)}\nServer output:\n${outputTail}`);
    }
  } catch (err) {
    if (child && !child.killed) {
      child.kill();
    }
    if (tempDir) {
      fs.rmSync(tempDir, { recursive: true, force: true });
    }
    restorePlaceholder();
    throw err;
  }

  return async () => {
    if (child && !child.killed) {
      child.kill();
      await new Promise<void>((resolve) => {
        const timer = setTimeout(resolve, 3_000);
        child.once('exit', () => {
          clearTimeout(timer);
          resolve();
        });
      });
    }
    if (tempDir) {
      fs.rmSync(tempDir, { recursive: true, force: true });
    }
  };
}
