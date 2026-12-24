"""Installs and updates Beeruva on a real Windows the way a person would.

Only for a throwaway computer such as a GitHub runner: it closes, installs and removes Beeruva for the current user.
    python installer/smoke.py dist 2.1.0
dist holds Beeruva-Setup.exe, test/v1.exe (version 1.2.0) and test/older.exe (this source as 2.0.9, which looks for
updates on 127.0.0.1:8099).
"""
import functools, hashlib, http.cookiejar, http.server, json, os, pathlib, shutil, subprocess, sys, threading, time, urllib.request, winreg

if os.environ.get("GITHUB_ACTIONS") != "true":
    sys.exit("This closes and removes the real Beeruva. Run it on a GitHub runner only.")

dist = pathlib.Path(sys.argv[1]).resolve()
setup = dist / "Beeruva-Setup.exe"
local = pathlib.Path(os.environ["LOCALAPPDATA"])
home = local / "Programs" / "Beeruva" / "Beeruva.exe"
data = local / "Beeruva"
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


def portable(exe, name):
    """Puts a copy where people unpack the download, and returns its path."""
    d = work / name / "Beeruva"
    d.mkdir(parents=True)
    for f in ("README.md", "THIRD_PARTY.txt"):
        (d / f).write_text("Beeruva")
    return pathlib.Path(shutil.copy(exe, d / "Beeruva.exe"))


def running():
    return subprocess.run(["tasklist", "/FI", "IMAGENAME eq Beeruva.exe", "/FO", "CSV", "/NH"], capture_output=True, text=True).stdout.count("Beeruva.exe")


def version():
    return json.loads((data / "running.json").read_text()).get("Version")


def value(key, name):
    try:
        with winreg.OpenKey(winreg.HKEY_CURRENT_USER, key) as k:
            return winreg.QueryValueEx(k, name)[0]
    except OSError:
        return None


new = sys.argv[2]
UNINSTALL = r"Software\Microsoft\Windows\CurrentVersion\Uninstall\Beeruva"
inbox.mkdir(parents=True)
bill = "Tax Invoice\nSold By: Kaveri Stores\nInvoice No: 12\nInvoice Date: 04/12/2026\nTotal 450\n"
(inbox / "document (3).txt").write_text(bill)

print("== version 1 is in use, with a folder and a move in its history")
v1 = portable(dist / "test" / "v1.exe", "Beeruva-windows")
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
check("version 1 is closed", a.p.poll() is not None and running() == 0)
check("version 1 is gone", not v1.exists() and not v1.parent.parent.exists(), str(list(work.rglob("*"))))
check("the new one is installed", home.exists())
check("Windows lists it", value(UNINSTALL, "DisplayVersion") == new, str(value(UNINSTALL, "DisplayVersion")))
check("Start menu", (pathlib.Path(os.environ["APPDATA"]) / "Microsoft/Windows/Start Menu/Programs/Beeruva.lnk").exists())
run = value(r"Software\Microsoft\Windows\CurrentVersion\Run", "Beeruva") or ""
check("it starts with Windows from its new place", str(home).lower() in run.lower(), run)

b = App(home)
s = b.ask("settings")
check("new version runs", s["version"] == new, str(s))
check("the folder came along, and asks before renaming", [f["path"].lower() for f in s["folders"]] == [str(inbox).lower()] and not s["folders"][0]["auto"], str(s))
h = b.ask("history")
check("the history came along", len(h) == 1 and h[0]["old"] == "document (3).txt", str(h))
u = b.ask("undo", {"ids": [m["id"] for m in h]})
check("an old move can be undone", u["done"] == 1 and (inbox / "document (3).txt").read_text() == bill, str(u))
subprocess.run([home, "--quit"], timeout=30)
check("--quit closes it", running() == 0 and b.p.poll() is not None)

print("== the app updates itself")
older = portable(dist / "test" / "older.exe", "Beeruva-2.0.9")
feed = work / "feed"
feed.mkdir()
shutil.copy(setup, feed / "Beeruva-Setup.exe")
sha = hashlib.sha256(setup.read_bytes()).hexdigest()


def publish(digest):
    (feed / "latest.json").write_text(json.dumps({"tag_name": "v" + new, "assets": [{"name": "Beeruva-Setup.exe", "browser_download_url": "http://127.0.0.1:8099/Beeruva-Setup.exe", "digest": "sha256:" + digest, "size": setup.stat().st_size}]}))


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
check("only the new one runs", wait(lambda: c.p.poll() is not None and running() == 1, 20), str(running()))
check("the older one is gone", wait(lambda: not older.exists(), 20))
check("the setup file is cleaned up", wait(lambda: not (data / "update").exists(), 20))

print("== it is removed")
r = subprocess.run([home.parent / "Uninstall.exe", "/S", "_?=" + str(home.parent)], timeout=60)
check("the app is gone", r.returncode == 0 and not home.exists() and running() == 0)
check("Windows no longer lists it", value(UNINSTALL, "DisplayVersion") is None)
check("records and files stay", (data / "index.db").exists() and (inbox / "document (3).txt").exists())

sys.exit("FAILED: " + ", ".join(failed) if failed else 0)
