"""Exercise the actual signed release artifact on disposable emulators only."""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess as sp
import tempfile
import time
import xml.etree.ElementTree as ET

serial = os.environ['ANDROID_SERIAL']
package = 'org.threadline.mobile'
if not re.fullmatch(r'emulator-[0-9]+', serial):
    raise RuntimeError("Requires a new emulator")


def adb(*args):
    return sp.check_output(['adb', '-s', serial, *args], text=True, timeout=120).strip()


def shell(*args):
    return adb('shell', *args)


adb('wait-for-device')
while shell('getprop', 'sys.boot_completed') != '1':
    time.sleep(1)
if shell('getprop', 'ro.kernel.qemu') != '1' or package in shell('pm', 'list', 'packages', package):
    raise RuntimeError('Use a clean emulator without ThreadKite')
shell('input', 'keyevent', 'KEYCODE_WAKEUP')
shell('wm', 'dismiss-keyguard')
prev = json.loads(Path('android/previous-release.json').read_text())
version = ET.parse('android/src/main/AndroidManifest.xml').getroot().attrib['{http://schemas.android.com/apk/res/android}versionName']
if not re.fullmatch(r'v[0-9]+[.][0-9]+[.][0-9]+', prev['tag']) or not re.fullmatch(r'[0-9]+[.][0-9]+[.][0-9]+', prev['version']):
    raise ValueError('Invalid release')
new = Path('.local/packages/ThreadKite-android-' + version + '.apk')
sp.run(['scripts/verify-android.sh', new], check=True, env={**os.environ, 'THREADKITE_OFFICIAL': '1'})
with tempfile.TemporaryDirectory() as tmp:
    old = Path(tmp)/'previous.apk'
    repo = os.environ.get('GITHUB_REPOSITORY', 'likesdiles/ThreadKite')
    if not re.fullmatch(r'[\w.-]+/[\w.-]+', repo):
        raise ValueError('Invalid GitHub repository')
    url = 'https://github.com/' + repo + '/releases/download/' + prev['tag'] + '/ThreadKite-android-' + prev['version'] + '.apk'
    sp.run(['curl','--proto','=https','--proto-redir','=https','--retry','3','-fsSL',url,'-o',old], check=True)
    if hashlib.sha256(old.read_bytes()).hexdigest() != prev['sha256']:
        raise ValueError('Previous release digest mismatch')
    first = ''
    for path, expected in [(old, prev['version']), (new, version)]:
        adb('install','-r',path)
        info = shell('dumpsys','package',package)
        stamp = re.search(r'firstInstallTime=(.+)', info)[1]
        if (first and first != stamp) or 'versionName=' + expected not in info:
            raise ValueError('Installation replaced user data or version mismatch')
        first = stamp
        if 'Status: ok' not in shell('am','start','-W','-n',package+'/.MainActivity'):
            raise RuntimeError('Unable to launch')
        time.sleep(3)
        if not shell('pidof', package):
            raise RuntimeError('Process exited on startup')
        print('Launched', expected, 'on API', shell('getprop','ro.build.version.sdk'))
