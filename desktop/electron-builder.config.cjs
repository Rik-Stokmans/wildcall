'use strict';
// electron-builder configuration. No paid certificates and no wine: the Mac app is
// ad-hoc signed (scripts/adhoc-sign.cjs, afterPack) so its signature is VALID, which
// is what keeps macOS from calling a downloaded copy "damaged"; Gatekeeper still asks
// once (System Settings -> Privacy & Security -> Open Anyway). Windows builds get the
// proper icon and version info when built on Windows (CI), where rcedit runs natively.
// The engine for each platform/arch is built by scripts/build-engine.mjs into
// build/bin/<platform>-<arch>/ and copied to <resources>/bin/ in the package.
//
// Release files (artifactName): Wildcall-<version>-mac-arm64.dmg (Apple chip),
// Wildcall-<version>-mac-x64.dmg (Intel Mac), Wildcall-<version>-win-x64.zip (Windows).
module.exports = {
  appId: 'com.rikstokmans.wildcall',
  productName: 'Wildcall',
  copyright: 'Copyright (c) Rik Stokmans',
  directories: { output: 'dist', buildResources: 'build' },
  files: ['src/**/*', 'package.json'],
  artifactName: '${productName}-${version}-${os}-${arch}.${ext}',
  icon: 'build/icon.png',
  asar: true,
  afterPack: './scripts/adhoc-sign.cjs',
  mac: {
    category: 'public.app-category.games',
    // electron-builder's own signing is off (it needs a certificate, and skips pull
    // requests); afterPack signs the whole bundle ad hoc instead, every time.
    identity: null,
    hardenedRuntime: false,
    target: [
      { target: 'dmg', arch: ['arm64', 'x64'] },
      { target: 'zip', arch: ['arm64', 'x64'] },
    ],
    extraResources: [{ from: 'build/bin/darwin-${arch}', to: 'bin', filter: ['wildcall'] }],
  },
  win: {
    // rcedit sets Wildcall.exe's icon, version and description. It runs natively on
    // Windows (CI); elsewhere it would need wine, so local cross-builds skip it.
    signAndEditExecutable: process.platform === 'win32',
    // The zip is what testers get: unzip, open Wildcall.exe. (A portable .exe unpacks
    // the whole app to %TEMP% on every start: slow, silent and re-scanned by antivirus.)
    target: [{ target: 'zip', arch: ['x64'] }],
    extraResources: [{ from: 'build/bin/win32-x64', to: 'bin', filter: ['wildcall.exe'] }],
  },
};
