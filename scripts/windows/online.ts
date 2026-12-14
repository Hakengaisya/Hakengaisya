import { execFileSync } from 'node:child_process';
import { mkdirSync, statSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { renderWindowsIcon, verifyWindowsIcon } from './icon.ts';

if (process.platform !== 'win32') throw new Error('Online setup requires a Windows build host.');
const root = fileURLToPath(new URL('../..', import.meta.url));
const out = path.join(root, 'dist', 'online');
const csc = path.join(
  process.env.SystemRoot ?? 'C:\\Windows',
  'Microsoft.NET',
  'Framework64',
  'v4.0.30319',
  'csc.exe',
);
const exe = path.join(out, 'Hakengaisya-Online-Setup.exe');
const test = process.argv.includes('--test');
mkdirSync(out, { recursive: true });
renderWindowsIcon(path.join(root, 'apps', 'agent-chat', 'web', 'public', 'hakengaisya.svg'), out);
const base = [
  '/nologo',
  '/platform:x64',
  '/optimize+',
  '/reference:System.Windows.Forms.dll',
  '/reference:System.Drawing.dll',
  '/reference:System.Web.Extensions.dll',
  '/reference:System.Net.Http.dll',
  `/win32icon:${path.join(out, 'hakengaisya.ico')}`,
  `/resource:${path.join(out, 'hakengaisya.ico')},brand.ico`,
  `/resource:${path.join(out, 'setup-logo.png')},brand.png`,
];
function compile(args: string[]) {
  execFileSync(csc, [...base, ...args, path.join(root, 'scripts', 'windows', 'OnlineSetup.cs')], {
    stdio: 'inherit',
    windowsHide: true,
  });
}
compile(['/target:winexe', `/out:${exe}`]);
verifyWindowsIcon(exe);
console.log(`Built ${path.basename(exe)} (${statSync(exe).size} bytes)`);
if (test) {
  const harness = path.join(out, 'OnlineSetupTests.exe');
  compile([
    '/target:exe',
    '/main:OnlineSetupTests',
    `/out:${harness}`,
    path.join(root, 'scripts', 'windows', 'OnlineSetupTests.cs'),
  ]);
  execFileSync(harness, process.argv.includes('--live') ? ['--live'] : [], {
    cwd: out,
    stdio: 'inherit',
    windowsHide: true,
    timeout: 180000,
  });
}
