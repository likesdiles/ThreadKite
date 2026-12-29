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


def ui_nodes():
    try:
        result = sh("uiautomator", "dump", "/sdcard/window.xml")
        if "dumped" in result:
            return list(ET.fromstring(sh("cat", "/sdcard/window.xml")).iter("node"))
    except (sp.CalledProcessError, ET.ParseError):
        pass
    return []


def invite_field(nodes, legacy):
    # Only the previous QA APK can report a plain field. Restrict entry to the
    # single editor on our native pairing page, never another app or dialog.
    ours = [n for n in nodes if n.get("package") == package]
    if not any(n.get("text") == "使用一次性链接" for n in ours):
        return None
    fields = [n for n in ours if n.get("class") == "android.widget.EditText" and n.get("enabled") == "true"]
    if len(fields) != 1:
        return None
    if not legacy and fields[0].get("password") != "true":
        raise RuntimeError("Invitation input must mask the pairing link")
    return fields[0]


def tap_node(node):
    l, t, r, b = map(int, re.findall(r"\d+", node.get("bounds")))
    sh("input", "tap", str((l+r)//2), str((t+b)//2))


def wait_for_system_ui(nodes):
    # Cold AOSP boot can put a system ANR above the activity. Only wait for
    # those system processes. Never dismiss a crash or a ThreadKite ANR.
    if not any(n.get("package") == "android" and
               re.match(r"^(System UI|Process system) isn['’]t responding", n.get("text", ""))
               for n in nodes):
        return False
    for node in nodes:
        if node.get("package") == "android" and node.get("resource-id") == "android:id/aerr_wait":
            tap_node(node)
            print("Waiting for the emulator system UI", flush=True)
            return True
    return False


def locate(text, click=False, scroll=False, timeout=45, legacy=False, alternate=None):
    deadline = time.monotonic() + timeout
    packages = set()
    while time.monotonic() < deadline:
        time.sleep(.5)
        nodes = ui_nodes()
        if not nodes or (text == "INPUT" and wait_for_system_ui(nodes)):
            continue
        field = invite_field(nodes, legacy) if text == "INPUT" else None
        for n in nodes:
            packages.add(n.get("package", ""))
            if text == "INPUT":
                if n is not field:
                    continue
            else:
                label = n.get("text") or n.get("content-desc") or ""
                if label.casefold() != text.casefold() and label != alternate:
                    continue
            l, t, r, b = map(int, re.findall(r"\d+", n.get("bounds")))
            if b-t < 12 or r-l < 12:
                continue
            if click:
                tap_node(n)
            found = text if text == "INPUT" else label
            print("Verified", found, flush=True)
            return found
        if scroll:
            sh("input", "swipe", str(width//2), str(height*8//10), str(width//2), str(height*4//10), "500")
    raise RuntimeError("Missing control " + text + " in " + str(sorted(packages)))


def tap(label, scroll=False):
    locate(label, True, scroll)


def check_reminders():
    # On the clean API 36 emulator inspect the installed system channels.
    # No assertion here implies a physical speaker or vibration motor.
    dump = sh("dumpsys", "notification")
    for key, level, pattern in [
        ("requests.v2", 4, [0, 220, 150, 220]),
        ("errors.v2", 4, [0, 650]),
        ("results.v2", 4, [0, 180]),
        ("checks.v2", 4, [0, 250]),
        ("quota.v2", 3, [0, 200]),
        ("connection", 2, None),
    ]:
        line = next((row for row in dump.splitlines() if "NotificationChannel{mId='" + key + "'" in row), "")
        if f"mImportance={level}," not in line or "mBypassDnd=false" not in line:
            raise RuntimeError("Unexpected importance or DND policy for " + key)
        if pattern:
            if (f"mVibrationPattern={pattern}" not in line or "mVibrationEnabled=true" not in line or
                    "mSound=content://settings/system/notification_sound" not in line):
                raise RuntimeError("Unexpected sound or vibration policy for " + key)
        elif "mSound=null" not in line or "mVibrationEnabled=false" not in line:
            raise RuntimeError("Connection must stay quiet")
    print("Verified reminder channels, vibration patterns and quiet connection", flush=True)


def pair(invite, legacy=False):
    value = invite.read_text()
    if not re.fullmatch(r"http://127\.0\.0\.1:[0-9]+/#[0-9a-f]{32}\.[0-9a-f]{64}", value):
        raise RuntimeError("Expected a local fixture")
    # A newly booted emulator can finish binding its input method late.
    # Only enter the fixture invite into the focused native password field.
    for attempt in range(3):
        locate("INPUT", True, timeout=60, legacy=legacy)
        field = invite_field(ui_nodes(), legacy)
        if field is None or field.get("focused") != "true":
            if attempt < 2:
                continue
            raise RuntimeError("Pairing input never received focus")
        focus = next((line for line in sh("dumpsys", "window").splitlines() if "mCurrentFocus=" in line), "")
        if package + "/" not in focus:
            raise RuntimeError("Pairing screen lost focus")
        if attempt:
            sh("input", "keycombination", "KEYCODE_CTRL_LEFT", "KEYCODE_A")
        try:
            sh("input", "text", value)
        except sp.SubprocessError:
            raise RuntimeError("Could not enter the fixture link") from None
        time.sleep(.7)
        if "mInputShown=true" in sh("dumpsys", "input_method"):
            sh("input", "keyevent", "BACK")
        tap("连接电脑")
        try:
            locate("确认连接", True, timeout=15)
            break
        except RuntimeError:
            if attempt == 2:
                raise

    locate("打开会话")


def station():
    # Only QA builds on a clean emulator are debuggable. Never log credentials.
    # SharedPreferences renames the old XML to .bak and writes its
    # replacement. A read during that window can see ENOENT or partial XML.
    # Never use the backup as evidence of a successful upgrade.
    for attempt in range(8):
        try:
            raw = sh("run-as", package, "sh -c 'cat shared_prefs/station-*.xml'")
            document = ET.fromstring(raw)
        except (sp.CalledProcessError, ET.ParseError):
            if attempt == 7:
                raise
            time.sleep(.2)
            continue
        return {n.get("name"): n.get("value", n.text) for n in document}


def expect_station(test, reason, timeout=45):
    for _ in range(timeout):
        prefs = station()
        if test(prefs):
            return prefs
        time.sleep(1)
    raise RuntimeError(reason)


def outage():
    # Removing adb reverse leaves open sockets alive. Lose the actual default
    # network and verify the monitor has closed its transport before sending.
    before = expect_station(lambda p: p.get("connection","").startswith("已连接"), "Never online")
    radios = [("wifi", "wifi_on"), ("data", "mobile_data")]
    enabled = [service for service,key in radios if sh("settings","get","global",key) != "0"]
    try:
        for service, _ in radios:
            sh("svc", service, "disable")
        expect_station(lambda p: p.get("connection") == "等待网络恢复", "Did not lose network")
        scenario.write_text("history-native-notice")
        time.sleep(3)
        if station()["after"] != before["after"]:
            raise RuntimeError("Transport still live during outage")
        scenario.write_text("history-native-proxy403")
    finally:
        for service in enabled:
            sh("svc", service, "enable")
    expect_station(lambda p: "拒绝" in p.get("disconnectReason","") and p.get("enabled")=="true",
                   "Temporary proxy denial did not preserve reception")
    scenario.write_text("history-native")
    expect_station(lambda p: p.get("enabled")=="true" and int(p["after"])==int(before["after"])+1 and
                   p.get("connection","").startswith("已连接"), "No recovery after temporary denial", 75)
    print("Verified offline cursor, temporary 403 recovery and replay",flush=True)


def soak(hours):
    # Long-run receiver test on the same disposable fixture. Every cycle
    # requires a new notification after cancelling the previous one.
    if not 0 < hours <= 72:
        raise ValueError("Choose up to 72 hours")
    deadline = time.monotonic() + hours * 3600
    cycle = 0
    sh("input", "keyevent", "HOME")
    while time.monotonic() < deadline:
        scenario.write_text("history-native")
        time.sleep(1)
        before = station()["after"]
        started = time.monotonic()
        if cycle % 5 == 0:
            outage()
        else:
            if cycle % 5 == 2:
                sh("am","kill",package)
            scenario.write_text("history-native-notice")
        def notices(lines):
            return [row for row in lines.splitlines() if "NotificationRecord(" in row and ":task:history " in row]
        for _ in range(75):
            time.sleep(1)
            after = notices(sh("dumpsys","notification"))
            if len(after) == 1 and int(station()["after"]) == int(before)+1:
                break
        else:
            raise RuntimeError("No new notification in soak cycle " + str(cycle))
        if sh("logcat","-b","crash","-d").find(package) >= 0:
            raise RuntimeError("App crash in soak cycle " + str(cycle))
        memory = sh("dumpsys","meminfo",package)
        pss = re.search(r"TOTAL PSS:\s*(\d+)", memory)
        print("Soak cycle",cycle,"elapsed seconds",round(time.monotonic()-started,2),"PSS KiB",pss[1] if pss else "unknown",flush=True)
        cycle += 1
        time.sleep(min(300,max(0,deadline-time.monotonic())))
    sh("am","start","-W","-n",package+"/.MainActivity")


adb("wait-for-device")
while sh("getprop", "sys.boot_completed") != "1":
    time.sleep(1)
if sh("getprop", "ro.kernel.qemu") != "1" or sh("pm", "list", "packages", package):
    raise RuntimeError("Use a clean emulator without ThreadKite")
width, height = map(int, re.findall(r"(\d+)x(\d+)", sh("wm", "size"))[-1])
# sys.boot_completed can precede the launcher and input service by many seconds.
sh("svc", "power", "stayon", "true")
sh("input", "keyevent", "KEYCODE_WAKEUP")
sh("wm", "dismiss-keyguard")
sh("input", "keyevent", "HOME")
for _ in range(30):
    nodes = ui_nodes()
    if not wait_for_system_ui(nodes) and any(
        n.get("package", "").startswith(("com.android.launcher", "com.google.android.apps.nexuslauncher"))
        for n in nodes
    ):
        break
    time.sleep(1)
else:
    raise RuntimeError("Emulator launcher did not become ready")
sh("settings", "put", "secure", "show_ime_with_hard_keyboard", "0")
previous = os.environ.get("THREADKITE_PREVIOUS_QA")
adb("install", "-g", previous or ".local/droid/qa.apk")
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
        pair(invite, legacy=bool(previous))
        tap("开启后台通知")
        if previous:
            expect_station(lambda p: "after" in p and p.get("enabled")=="true","Missing previous cursor")
            # Seed non-default settings in this synthetic debuggable profile only.
            sh("am","force-stop",package)
            # Keep the non-default schedule migration check, but place the
            # quiet hour well outside the notification and soak assertions.
            local_hour = int(sh("date", "+%H"))
            values = {"quietStart": (local_hour + 12) % 24, "quietEnd": (local_hour + 13) % 24,
                      "repeats": 2, "interval": 10}
            name = sh("run-as",package,"sh -c 'ls shared_prefs/station-*.xml'")
            if not re.fullmatch(r"shared_prefs/station-[0-9a-f-]+[.]xml",name):
                raise RuntimeError("Expected a single QA station")
            doc = ET.fromstring(sh("run-as",package,"cat",name))
            for node in list(doc):
                if node.get("name") in values:
                    doc.remove(node)
            for key,value in values.items():
                ET.SubElement(doc, "int", name=key, value=str(value))
            sp.run(["adb","-s",serial,"shell","-T","run-as",package,"sh -c 'cat > " + name + "'"],
                   input=ET.tostring(doc,encoding="utf-8"),check=True,timeout=30)
            sh("am","start","-W","-n",package+"/.MainActivity","-a","settings")
            old = expect_station(lambda p: all(p.get(k)==str(v) for k,v in values.items()),"Missing schedule")
            sh("input","keyevent","HOME")
            adb("install","-r","-g",".local/droid/qa.apk")
            time.sleep(4)
            current = station()
            for key in ("pair","device","enabled","after","epoch","quietStart","quietEnd","repeats","interval"):
                if current.get(key) != old.get(key):
                    raise RuntimeError("Changed station field: " + key)
            outage()
            print("Verified paired upgrade and reception before reopening",flush=True)
            sh("am","start","-W","-n",package+"/.MainActivity","-a","settings")
        tap("声音与振动", scroll=True)
        tap("测试审批与提问", scroll=True)
        time.sleep(1)
        check_reminders()
        if not any("tag=preview:requests " in row and "channel=requests.v2 " in row
                   for row in sh("dumpsys", "notification").splitlines()):
            raise RuntimeError("Approval preview used the wrong channel")
        sh("input", "keyevent", "BACK")
        tap("打开会话")
        # Compact WebView puts attachments in the composer tools dialog.
        if locate("添加文件", click=True, alternate="更多输入工具") == "更多输入工具":
            tap("添加文件")
        tap("attachment.txt")
        locate("移除 attachment.txt")
        for mode in ("yes", "no"):
            sh("cmd", "uimode", "night", mode)
            time.sleep(1)
            locate("移除 attachment.txt")
        scenario.write_text("history-native-notice")
        time.sleep(2)
        sh("cmd", "statusbar", "expand-notifications")
        locate("点按返回对应会话")
        if not any(":task:history " in row and "channel=results.v2 " in row
                   for row in sh("dumpsys", "notification").splitlines()):
            raise RuntimeError("Task completion used the wrong channel")
        # The fixture emits on transitions only. Leave the notice scenario
        # before outage() requests a second, distinct event for replay.
        scenario.write_text("history-native")
        tap("点按返回对应会话")
        locate("移除 attachment.txt")
        tap("连接详情")
        tap("预览脱敏诊断包", scroll=True)
        tap("保存诊断包", scroll=True)
        tap("Save")
        # Android may create an empty document before returning its URI.
        for _ in range(45):
            time.sleep(1)
            try:
                report = json.loads(sh("cat", "/sdcard/Download/ThreadKite-diagnostics.json"))
                break
            except (json.JSONDecodeError, sp.CalledProcessError):
                pass
        else:
            raise RuntimeError("Diagnostics document was not committed")
        if report["format"] != 1 or "127.0.0.1" in str(report):
            raise RuntimeError("Unexpected diagnostics")
        if not previous and not os.environ.get("THREADKITE_SOAK_HOURS"):
            sh("input","keyevent","HOME")
            time.sleep(2)
            outage()
        if os.environ.get("THREADKITE_SOAK_HOURS"):
            soak(float(os.environ["THREADKITE_SOAK_HOURS"]))
        scenario.write_text("history-native-revoke")
        time.sleep(1)
        sh("am", "force-stop", package)
        sh("am", "start", "-W", "-n", package+"/.MainActivity")
        tap("使用新邀请重新配对")
        pair(root / "replacement")
        tap("打开会话")
        # WebView's accessibility subtree can disappear after re-creation.
        # Confirm an authenticated API response for the replacement credential.
        for _ in range(90):
            if (root / "reconnected").exists():
                break
            time.sleep(.5)
        else:
            raise RuntimeError("No authenticated reply after pairing")
        print("Android smoke passed")
    finally:
        try:
            if port:
                adb("reverse", "--remove", port)
        finally:
            scenario.write_text("stop")
            server.wait(timeout=10)
