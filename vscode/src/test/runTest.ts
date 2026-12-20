// Runs the integration suite (suite.ts) inside VS Code with
// @vscode/test-electron: builds the Go binary, makes a throw-away profile
// and workspace, and launches VS Code on them with this extension loaded.
//
//   pnpm run test:integration
//
// VSCODE_EXECUTABLE picks the VS Code binary; on macOS an installed
// /Applications/Visual Studio Code.app is used, else test-electron
// downloads one into .vscode-test/. PM_TEST_ONLINE=1 adds an HTTPS request
// to example.com (checks the CA variables end to end). PM_TEST_EXTENSION
// loads the extension from another folder (an unpacked .vsix).

import { execFileSync } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { runTests } from '@vscode/test-electron';

async function main(): Promise<void> {
  // PM_TEST_EXTENSION runs the suite against another copy of the
  // extension, e.g. an unpacked .vsix (its extension/ folder).
  const repo = path.resolve(__dirname, '../../..');
  const extDir = process.env.PM_TEST_EXTENSION ?? path.resolve(__dirname, '../..');
  const work = fs.mkdtempSync(path.join(os.tmpdir(), 'pm-vscode-test-'));
  const bin = path.join(work, process.platform === 'win32' ? 'peeling-machine.exe' : 'peeling-machine');
  console.log(`building ${bin}`);
  execFileSync('go', ['build', '-o', bin, './cmd/peeling-machine'], { cwd: repo, stdio: 'inherit' });

  const workspace = path.join(work, 'workspace');
  fs.mkdirSync(workspace);
  // The debuggee: fetches every URL it is given through the proxy
  // variables (Node 24 / 22.21+ with NODE_USE_ENV_PROXY), prints the
  // statuses and fails on any error.
  fs.writeFileSync(
    path.join(workspace, 'fetch.js'),
    `(async () => {
  for (const u of process.argv.slice(2)) {
    const r = await fetch(u);
    console.log('PM-TEST', u, r.status, (await r.text()).length);
  }
})().catch((e) => { console.error('PM-TEST failed', e); process.exitCode = 1; });
`,
  );

  let vscodeExecutablePath = process.env.VSCODE_EXECUTABLE;
  const mac = '/Applications/Visual Studio Code.app/Contents/MacOS/Code';
  if (!vscodeExecutablePath && process.platform === 'darwin' && fs.existsSync(mac)) vscodeExecutablePath = mac;

  try {
    await runTests({
      vscodeExecutablePath,
      extensionDevelopmentPath: extDir,
      extensionTestsPath: path.join(__dirname, 'suite'),
      launchArgs: [
        workspace,
        '--disable-extensions',
        '--disable-workspace-trust',
        '--skip-welcome',
        '--skip-release-notes',
        '--user-data-dir',
        path.join(work, 'user-data'),
        '--extensions-dir',
        path.join(work, 'extensions'),
      ],
      extensionTestsEnv: {
        PM_TEST_BINARY: bin,
        PM_TEST_WORK: work,
        PM_TEST_ONLINE: process.env.PM_TEST_ONLINE ?? '',
      },
    });
  } finally {
    if (!process.env.PM_TEST_KEEP) fs.rmSync(work, { recursive: true, force: true });
    else console.log(`kept ${work}`);
  }
}

main().catch((e) => {
  console.error(e);
  process.exit(1);
});
