'use strict';
// electron-builder afterPack hook: ad-hoc sign the packed Mac app, the whole bundle,
// so `codesign --verify --deep --strict` passes. Without it the Electron binary keeps
// its original linker signature, which no longer matches the modified bundle, and a
// downloaded (quarantined) copy is reported as "damaged" with no way to open it.
// Ad hoc means no certificate: Gatekeeper still asks once ("Open Anyway").
const { execFileSync } = require('node:child_process');
const path = require('node:path');

module.exports = async function adhocSign(context) {
  if (context.electronPlatformName !== 'darwin' && context.electronPlatformName !== 'mas') return;
  if (process.platform !== 'darwin') {
    console.warn('  • ad-hoc signing skipped: codesign only exists on macOS');
    return;
  }
  const app = path.join(context.appOutDir, `${context.packager.appInfo.productFilename}.app`);
  console.log(`  • ad-hoc signing ${app}`);
  execFileSync('codesign', ['--force', '--deep', '--sign', '-', '--timestamp=none', app], { stdio: 'inherit' });
  execFileSync('codesign', ['--verify', '--deep', '--strict', '--verbose=2', app], { stdio: 'inherit' });
};
