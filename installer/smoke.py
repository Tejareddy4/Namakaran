"""Installs and updates Namakaran on a real Windows the way a person would.

Only for a throwaway computer such as a GitHub runner: it closes, installs and removes Namakaran for the current user.
    python installer/smoke.py dist 2.2.0
dist holds Namakaran-Setup.exe, test/v1.exe (version 1.2.0), test/older.exe (this source as 2.0.9) and
test/Beeruva-Setup.exe (version 2.1.0, before the app got a new name). The last two look for updates on 127.0.0.1:8099.
"""
import ctypes, ctypes.wintypes, functools, hashlib, http.cookiejar, http.server, json, os, pathlib, shutil, subprocess, sys, threading, time, urllib.request, winreg

if os.environ.get("GITHUB_ACTIONS") != "true":
    sys.exit("This closes and removes the real Namakaran. Run it on a GitHub runner only.")

dist = pathlib.Path(sys.argv[1]).resolve()
setup = dist / "Namakaran-Setup.exe"
local = pathlib.Path(os.environ["LOCALAPPDATA"])
home = local / "Programs" / "Namakaran" / "Namakaran.exe"
data = local / "Namakaran"
work = pathlib.Path("C:/beeruva-try")
inbox = work / "Old downloads"
failed = []


def check(name, good, more=""):
    print("ok   " if good else "FAIL ", name, "" if good else more, flush=True)
    if not good:
        failed.append(name)


def wait(what, seconds=60):
    end = time.time() + seconds
    while time.time() < end:
        try:
            if what():
                return True
        except OSError:
            pass
        time.sleep(0.3)
    return False


class App:
    def __init__(self, exe, *args):
        self.p = subprocess.Popen([exe, "-headless", *args], stdout=subprocess.PIPE, text=True)
        link = self.p.stdout.readline().strip()
        self.base = link.split("/open")[0]
        jar = urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar())
        self.o = urllib.request.build_opener(urllib.request.ProxyHandler({}), jar)
        self.o.open(link).read()

    def ask(self, path, body=None):
        r = urllib.request.Request(self.base + "/api/" + path, None if body is None else json.dumps(body).encode(), {"Content-Type": "application/json"})
        return json.load(self.o.open(r, timeout=60))

    def idle(self):
        time.sleep(1)
        assert wait(lambda: not self.ask("status")["busy"], 90), "still busy"


def portable(exe, name, app="Namakaran"):
    """Puts a copy where people unpack the download, and returns its path."""
    d = work / name / app
    d.mkdir(parents=True)
    for f in ("README.md", "THIRD_PARTY.txt"):
        (d / f).write_text("Namakaran")
    return pathlib.Path(shutil.copy(exe, d / (app + ".exe")))


def running(app="Namakaran"):
    return subprocess.run(["tasklist", "/FI", f"IMAGENAME eq {app}.exe", "/FO", "CSV", "/NH"], capture_output=True, text=True).stdout.count(app + ".exe")


def apps():
    """Copies of the app itself. Its helper that reads files is the same program, started with the word worker."""
    q = "@(Get-CimInstance Win32_Process -Filter \"Name='Namakaran.exe'\" | Where-Object CommandLine -notlike '* worker').Count"
    return int(subprocess.run(["powershell", "-NoProfile", "-Command", q], capture_output=True, text=True).stdout)


user = ctypes.windll.user32
EACH = ctypes.WINFUNCTYPE(ctypes.c_bool, ctypes.wintypes.HWND, ctypes.wintypes.LPARAM)


def windows(parent=None):
    """The visible windows on the desktop, or the parts of one window: a list of handle, kind and text."""
    out = []

    def add(w, _):
        kind, text = ctypes.create_unicode_buffer(300), ctypes.create_unicode_buffer(300)
        user.GetClassNameW(w, kind, 300)
        user.GetWindowTextW(w, text, 300)
        if user.IsWindowVisible(w):
            out.append((w, kind.value, text.value.replace("&", "")))
        return True

    user.EnumChildWindows(parent, EACH(add), 0) if parent else user.EnumWindows(EACH(add), 0)
    return out


def parts(title):
    return [c for w, kind, text in windows() if kind == "#32770" and text.startswith(title) for c in windows(w)]


def press(title, button):
    """Waits for a button in the setup or the uninstaller and clicks it."""
    found = lambda: [w for w, kind, text in parts(title) if kind == "Button" and text.startswith(button) and user.IsWindowEnabled(w)]
    good = wait(found, 40)
    check(f"{title}: {button}", good, str(parts(title)))
    if good:
        time.sleep(0.7)
        shot(f"{title} {button}")
        user.PostMessageW(ctypes.wintypes.HWND(found()[0]), 0xF5, 0, 0)  # BM_CLICK


def shot(name):
    (dist / "shots").mkdir(exist_ok=True)
    to = dist / "shots" / (f"{len(list((dist / 'shots').iterdir())) + 1}-" + name.replace(" ", "-").replace(",", "") + ".png")
    subprocess.run(["powershell", "-NoProfile", "-Command", f"Add-Type -A System.Windows.Forms,System.Drawing; $s=[Windows.Forms.Screen]::PrimaryScreen.Bounds; $b=New-Object Drawing.Bitmap $s.Width,$s.Height; [Drawing.Graphics]::FromImage($b).CopyFromScreen(0,0,0,0,$b.Size); $b.Save('{to}')"])


def screens():
    return [w for w, kind, text in windows() if kind == "Chrome_WidgetWin_1" and text == "Namakaran"]


def version():
    return json.loads((data / "running.json").read_text()).get("Version")


def value(key, name):
    try:
        with winreg.OpenKey(winreg.HKEY_CURRENT_USER, key) as k:
            return winreg.QueryValueEx(k, name)[0]
    except OSError:
        return None


new = sys.argv[2]
UNINSTALL = r"Software\Microsoft\Windows\CurrentVersion\Uninstall\Namakaran"
inbox.mkdir(parents=True)
bill = "Tax Invoice\nSold By: Kaveri Stores\nInvoice No: 12\nInvoice Date: 04/12/2026\nTotal 450\n"
(inbox / "document (3).txt").write_text(bill)

print("== version 1 is in use, with a folder and a move in its history")
v1 = portable(dist / "test" / "v1.exe", "Beeruva-windows", "Beeruva")
a = App(v1)
a.ask("settings", {"settings": {"library": str(work / "Library"), "autostart": "1"}})
a.ask("folders/add", {"path": str(inbox)})
a.idle()
a.ask("scan", {})
a.idle()
ids = [s["id"] for s in a.ask("suggestions")]
a.ask("apply", {"ids": ids})
a.idle()
check("version 1 moved the file", ids and not list(inbox.iterdir()), str(ids))

print("== the setup replaces it while it runs")
r = subprocess.run([setup, "/S"], timeout=120)
check("setup says it worked", r.returncode == 0, str(r.returncode))
check("version 1 is closed", a.p.poll() is not None and running("Beeruva") == 0)
check("version 1 is gone", not v1.exists() and not v1.parent.parent.exists(), str(list(work.rglob("*"))))
check("the new one is installed", home.exists())
check("Windows lists it", value(UNINSTALL, "DisplayVersion") == new, str(value(UNINSTALL, "DisplayVersion")))
check("Start menu", (pathlib.Path(os.environ["APPDATA"]) / "Microsoft/Windows/Start Menu/Programs/Namakaran.lnk").exists())
run = value(r"Software\Microsoft\Windows\CurrentVersion\Run", "Namakaran") or ""
check("it starts with Windows from its new place", str(home).lower() in run.lower(), run)

b = App(home)
s = b.ask("settings")
check("new version runs", s["version"] == new, str(s))
check("the folder came along, and asks before renaming", [f["path"].lower() for f in s["folders"]] == [str(inbox).lower()] and not s["folders"][0]["auto"], str(s))
h = b.ask("history")
MENU = r"Software\Classes\SystemFileAssociations\.pdf\shell\Namakaran\command"
check("it is in the right-click menu", str(home).lower() in (value(MENU, "") or "").lower(), str(value(MENU, "")))
card = work / "elsewhere" / "scan 7.txt"
card.parent.mkdir()
card.write_text("Tax Invoice\nSold By: Godavari Traders\nInvoice No: 7\nInvoice Date: 05/12/2026\n")
picks = [card.with_name(f"scan {i}.txt") for i in (8, 9)]
for i, p in enumerate(picks):
    p.write_text(card.read_text().replace("Godavari", ["Krishna", "Penna"][i]))
for p in [card, *picks]:  # several files selected: Windows starts the app once for each
    subprocess.Popen([home, "--name", str(p)])
check("right-clicked files get their names", wait(lambda: sorted(p.name for p in card.parent.iterdir()) == [f"{n} Traders Invoice 2026-12-05.txt" for n in ("Godavari", "Krishna", "Penna")], 60), str(list(card.parent.iterdir())))
check("and are found by a search", [f["name"] for f in b.ask("search?q=krishna+invoice")["files"]] == ["Krishna Traders Invoice 2026-12-05.txt"])
check("the history came along", len(h) == 1 and h[0]["old"] == "document (3).txt", str(h))
u = b.ask("undo", {"ids": [m["id"] for m in h]})
check("an old move can be undone", u["done"] == 1 and (inbox / "document (3).txt").read_text() == bill, str(u))
subprocess.run([home, "--quit"], timeout=30)
check("--quit closes it", running() == 0 and b.p.poll() is not None)

print("== the app updates itself")
older = portable(dist / "test" / "older.exe", "Namakaran-2.0.9")
feed = work / "feed"
feed.mkdir()
shutil.copy(setup, feed / "Namakaran-Setup.exe")
sha = hashlib.sha256(setup.read_bytes()).hexdigest()


def publish(digest):
    names = ["Beeruva-Setup.exe", "Namakaran-Setup.exe"]  # version 2.1.0 looks for the first one
    (feed / "latest.json").write_text(json.dumps({"tag_name": "v" + new, "assets": [{"name": n, "browser_download_url": "http://127.0.0.1:8099/Namakaran-Setup.exe", "digest": "sha256:" + digest, "size": setup.stat().st_size} for n in names]}))


class Quiet(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *a):
        pass


web = http.server.ThreadingHTTPServer(("127.0.0.1", 8099), functools.partial(Quiet, directory=str(feed)))
threading.Thread(target=web.serve_forever, daemon=True).start()

c = App(older)
publish("0" * 64)
check("it sees the new version", c.ask("update/check", {})["version"] == new)
c.ask("update/install", {})
wait(lambda: c.ask("update")["error"], 30)
st = c.ask("update")
check("a changed download is refused", "thrown away" in st["error"] and c.p.poll() is None and version() == "2.0.9", str(st))
publish(sha)
c.ask("update/check", {})
c.ask("update/install", {})
check("the new version opens by itself", wait(lambda: version() == new, 90))
check("only the new one runs", wait(lambda: c.p.poll() is not None and apps() == 1, 20), str(apps()))
check("the older one is gone", wait(lambda: not older.exists(), 20))
check("the setup file is cleaned up", wait(lambda: not (data / "update").exists(), 20))

print("== it is removed from its own settings")
subprocess.run([home, "--quit"], timeout=30)  # the one that the update opened
c = App(home)
check("the button is there", c.ask("settings")["canRemove"])
model = data / "ai" / "Qwen3.5-0.8B-Q4_K_M.gguf"
model.parent.mkdir(exist_ok=True)
model.write_bytes(bytes(5 << 20))
c.ask("remove", {})
press("Namakaran Uninstall", "Remove")
press("Namakaran Uninstall", "Close")
check("the app is gone", wait(lambda: not home.parent.exists(), 20) and running() == 0)
check("Windows no longer lists it", value(UNINSTALL, "DisplayVersion") is None)
check("the right-click menu is clean", value(MENU, "") is None)
check("the AI is gone", not model.parent.exists())
check("records and files stay", (data / "index.db").exists() and (inbox / "document (3).txt").exists())

print("== it is installed by hand, opened, and removed with everything")
p = subprocess.Popen([setup])
press("Namakaran Setup", "Install")
press("Namakaran Setup", "Finish")
check("its window opens", wait(screens, 60), str([w[1:] for w in windows()]))
time.sleep(3)
shot("app")
subprocess.Popen(value(UNINSTALL, "UninstallString"))
wait(lambda: [1 for w in parts("Namakaran Uninstall") if w[2].startswith("Also remove settings")], 30)
for w, kind, text in parts("Namakaran Uninstall"):
    if text.startswith("Also remove settings"):
        user.PostMessageW(ctypes.wintypes.HWND(w), 0xF5, 0, 0)
press("Namakaran Uninstall", "Remove")
press("Namakaran Uninstall", "Close")
check("the app and its window are gone", wait(lambda: not home.parent.exists() and not screens(), 20) and running() == 0)
check("nothing is left", not data.exists(), str(list(data.rglob("*"))))
check("the files stay", (inbox / "document (3).txt").read_text() == bill)

print("== it is removed without questions")
subprocess.run([setup, "/S"], timeout=60, check=True)
c = App(home)
r = subprocess.run([home.parent / "Uninstall.exe", "/S", "_?=" + str(home.parent)], timeout=60)
check("the app is gone", r.returncode == 0 and not home.exists() and running() == 0)
check("records stay", (data / "index.db").exists())

print("== Beeruva 2.1.0 is installed, and updates itself to the new name")
shutil.rmtree(data)
before, desk = local / "Programs" / "Beeruva" / "Beeruva.exe", pathlib.Path.home() / "Desktop"
links = pathlib.Path(os.environ["APPDATA"]) / "Microsoft/Windows/Start Menu/Programs"
subprocess.run([dist / "test" / "Beeruva-Setup.exe", "/S"], timeout=60, check=True)
shutil.copy(links / "Beeruva.lnk", desk / "Beeruva.lnk")
d = App(before)
check("2.1.0 runs", d.ask("settings")["version"] == "2.1.0" and (local / "Beeruva" / "index.db").exists())
d.ask("autostart", {"on": True})
d.ask("folders/add", {"path": str(inbox), "deep": True, "auto": False})
d.ask("update/check", {})
check("it sees the new version", d.ask("update")["version"] == new, str(d.ask("update")))
d.ask("update/install", {})
check("the new one opens by itself", wait(lambda: version() == new, 90))
check("only the new one runs", apps() == 1 and running("Beeruva") == 0 and d.p.poll() is not None, str(apps()))
check("Beeruva is gone", not before.parent.exists() and not (links / "Beeruva.lnk").exists() and value(UNINSTALL.replace("Namakaran", "Beeruva"), "DisplayVersion") is None, str(list((local / "Programs").rglob("*eeruva*"))))
check("the desktop shortcut has the new name", (desk / "Namakaran.lnk").exists() and not (desk / "Beeruva.lnk").exists())
RUN = r"Software\Microsoft\Windows\CurrentVersion\Run"
check("the new one starts with Windows", str(home).lower() in (value(RUN, "Namakaran") or "").lower() and value(RUN, "Beeruva") is None)
check("the records moved", (data / "index.db").exists() and not (local / "Beeruva").exists())
subprocess.run([home, "--quit"], timeout=30)
e = App(home)
check("the folder came along", [f["path"].lower() for f in e.ask("settings")["folders"]] == [str(inbox).lower()])
subprocess.run([home, "--quit"], timeout=30)

sys.exit("FAILED: " + ", ".join(failed) if failed else 0)
