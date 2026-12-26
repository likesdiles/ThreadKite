"""Run only on a new, English Android emulator. Never reuse a phone or install over user data."""
import json
import os
from pathlib import Path
import re
import subprocess as sp
import tempfile
import time
import xml.etree.ElementTree as ET

package = "org.threadline.mobile"
serial = os.environ["ANDROID_SERIAL"]
if not re.fullmatch("emulator-[0-9]+", serial):
    raise RuntimeError("Use a disposable emulator")


def adb(*args):
    return sp.check_output(["adb", "-s", serial, *args], timeout=60, text=True).strip()


def sh(*args):
    return adb("shell", *args)


def locate(text, click=False, scroll=False):
    deadline = time.monotonic() + 35
    while time.monotonic() < deadline:
        time.sleep(.5)
        try:
            result = sh("uiautomator", "dump", "/sdcard/window.xml")
        except sp.CalledProcessError:
            continue
        if "dumped" not in result:
            continue
        for n in ET.fromstring(sh("cat", "/sdcard/window.xml")).iter("node"):
            label = n.get("text") or n.get("content-desc") or ""
            if n.get("class").endswith("EditText"):
                label = "INPUT"
            if label.casefold() != text.casefold():
                continue
            l, t, r, b = map(int, re.findall(r"\d+", n.get("bounds")))
            if b-t < 12 or r-l < 12:
                continue
            if click:
                sh("input", "tap", str((l+r)//2), str((t+b)//2))
            print("Verified", text, flush=True)
            return
        if scroll:
            sh("input", "swipe", str(width//2), str(height*8//10), str(width//2), str(height*4//10), "500")
    raise RuntimeError("Missing control " + text)


def tap(label, scroll=False):
    locate(label, True, scroll)


def pair(invite):
    locate("INPUT", True)
    value = invite.read_text()
    if not re.fullmatch(r"http://127\.0\.0\.1:[0-9]+/#[0-9a-f]{32}\.[0-9a-f]{64}", value):
        raise RuntimeError("Expected a local fixture")
    sh("input", "text", value)
    if "mInputShown=true" in sh("dumpsys", "input_method"):
        sh("input", "keyevent", "BACK")
    tap("连接电脑")
    tap("确认连接")
    locate("打开会话")


adb("wait-for-device")
while sh("getprop", "sys.boot_completed") != "1":
    time.sleep(1)
if sh("getprop", "ro.kernel.qemu") != "1" or sh("pm", "list", "packages", package):
    raise RuntimeError("Use a clean emulator without ThreadKite")
width, height = map(int, re.findall(r"(\d+)x(\d+)", sh("wm", "size"))[-1])
sh("input", "keyevent", "KEYCODE_WAKEUP")
sh("wm", "dismiss-keyguard")
adb("install", "-g", ".local/droid/qa.apk")
with tempfile.TemporaryDirectory(prefix="tl-usage-", dir="/tmp") as temp:
    root = Path(temp).resolve()
    scenario = root / "scenario"
    scenario.write_text("history-native")
    sp.run(["go", "build", "-o", root/"fixture", "web/tests/usage_fixture.go"], check=True)
    server = sp.Popen([root/"fixture", Path("web/dist").resolve()], cwd=root, env={**os.environ, "HOME": str(root)})
    port = ""
    try:
        invite = root / "invite"
        for _ in range(100):
            if invite.exists():
                break
            time.sleep(.1)
        port = "tcp:" + re.search(r":(\d+)/", invite.read_text())[1]
        adb("reverse", port, port)
        adb("push", str(scenario), "/sdcard/Download/attachment.txt")
        sh("am", "broadcast", "-a", "android.intent.action.MEDIA_SCANNER_SCAN_FILE", "-d", "file:///sdcard/Download/attachment.txt")
        sh("am", "start", "-W", "-n", package+"/.MainActivity")
        pair(invite)
        tap("开启后台通知")
        tap("打开会话")
        tap("添加文件")
        tap("attachment.txt")
        locate("移除 attachment.txt")
        scenario.write_text("history-native-notice")
        time.sleep(2)
        sh("cmd", "statusbar", "expand-notifications")
        tap("点按返回对应会话")
        locate("移除 attachment.txt")
        tap("连接详情")
        tap("预览脱敏诊断包", scroll=True)
        tap("保存诊断包", scroll=True)
        tap("Save")
        time.sleep(2)
        report = json.loads(sh("cat", "/sdcard/Download/ThreadKite-diagnostics.json"))
        if report["format"] != 1 or "127.0.0.1" in str(report):
            raise RuntimeError("Unexpected diagnostics")
        scenario.write_text("history-native-revoke")
        time.sleep(1)
        sh("am", "force-stop", package)
        sh("am", "start", "-W", "-n", package+"/.MainActivity")
        tap("使用新邀请重新配对")
        pair(root / "replacement")
        tap("打开会话")
        locate("添加文件")
        print("Android smoke passed")
    finally:
        if port:
            adb("reverse", "--remove", port)
        scenario.write_text("stop")
        server.wait(timeout=10)
