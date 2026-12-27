# Namakaran

A small Windows app that gives badly named files a proper name, based on what is inside them, and finds them again by name, person, place or what a photo shows. Everything runs on your computer.

| Before | After |
|---|---|
| `other 1.jpg` | `Ravi Kumar Aadhaar Card.jpg` |
| `other 1 copy copy.jpg` | `Ravi Kumar Aadhaar Card (2).jpg` |
| `document (3).pdf` | `Kaveri Electronics Invoice 2026-12-04.pdf` |
| `IMG_20260511_137.jpg` | `Sunset over ocean 2026-05-11.jpg` |
| `WhatsApp Image 2026-06-02.jpeg` | `Ravi Kumar Income Certificate 2025-06-02 valid 2025-2026.jpeg` |

Files stay in their folder. Names that are already clear are left alone.

"Namakaran" (నామకరణం, नामकरण) is the ceremony in which a newborn child gets its name. This app does that for files.

Up to version 2.1 the app was called Beeruva. The setup replaces it, and folders, settings, history and the local AI carry over.

## Download and install

**[Download Namakaran-Setup.exe](https://github.com/Tejareddy4/Namakaran/releases/latest/download/Namakaran-Setup.exe)** (64-bit Windows 10 or 11)

1. Click the link. Your browser saves `Namakaran-Setup.exe` in your **Downloads** folder.
2. Open **Downloads** in File Explorer (or press `Ctrl` + `J` in the browser) and double-click `Namakaran-Setup.exe`.
3. Windows may show "Windows protected your PC", because the app has no paid signature yet. Choose **More info**, then **Run anyway**.
4. Choose **Install**, or **Update** if you already have Namakaran. No administrator password is needed.
5. Namakaran opens. Later you will find it in the **Start menu**.

An older version, also one called Beeruva, does not have to be closed or removed first. The setup does that; see [Updating](#updating).

To check that a download is the real one, run `Get-FileHash "$HOME\Downloads\Namakaran-Setup.exe"` in PowerShell and compare the code with [SHA256SUMS.txt](https://github.com/Tejareddy4/Namakaran/releases/latest/download/SHA256SUMS.txt).

### Without installing

1. Download [Namakaran-portable.zip](https://github.com/Tejareddy4/Namakaran/releases/latest/download/Namakaran-portable.zip). It is also saved in **Downloads**.
2. Right-click the zip and choose **Extract All**. Do not open the app from inside the zip.
3. Open the new folder, then `Namakaran`, and double-click `Namakaran.exe`.

Every version is on the [releases page](https://github.com/Tejareddy4/Namakaran/releases).

### Where everything is

| What | Where |
|---|---|
| The download | `Downloads\Namakaran-Setup.exe`. You can delete it after installing |
| The installed app | `%LOCALAPPDATA%\Programs\Namakaran` |
| Settings, history and the local AI | `%LOCALAPPDATA%\Namakaran` |
| Your files | Where they always were |

Paste a `%LOCALAPPDATA%` path into the address bar of File Explorer to open it.

## Updating

When a new version is out, a yellow **Update** button appears in Namakaran. Press it, and Namakaran downloads the new version, closes, and opens again as the new one. **Settings**, then **Updates**, has a **Check now** button and two switches:

- **Look for updates once a day** is on at first.
- **Install updates by itself** is off at first. Turn it on and updates install while Namakaran has nothing to do.

You can also open a newer `Namakaran-Setup.exe` yourself. Versions before 2.1 have no Update button, so they need this once.

What happens to the old version:

- It is closed and replaced. If it was running from another folder, such as an unpacked zip in Downloads, that copy goes to the Recycle Bin. When you keep files of your own in the same folder, only the app itself goes.
- Copies that are not running, and the downloaded zip files, stay. Delete them yourself if you like.
- Your folders, settings, history, Undo and the local AI are kept.

## Uninstalling

In Namakaran, open **Settings** and press **Remove Namakaran**. Or open Windows **Settings**, then **Apps**, find **Namakaran** and choose **Uninstall**. You do not have to close it first.

One page asks what else should go:

- **Settings and history** stay unless you tick the box. If you install Namakaran again, it carries on where it stopped.
- **The local AI** goes unless you clear the box, because it takes more than 1 GB. It can be downloaded again.

Your files are not touched and keep the names they have now. If you want old names back, use Undo in **Renamed** before you remove the app.

If you use the version without installing, choose **Quit** and delete its folder.

## Use it

1. Open Namakaran from the Start menu.
2. Choose a folder, such as Downloads. With **Rename without asking** on, Namakaran renames what it is sure about by itself. With it off, every name waits for your approval in **To check**.
3. Press **Download** once to get the local AI (about 1 GB). Without it, Namakaran still names documents it knows, such as Aadhaar and PAN cards, invoices and marks memos. The AI is needed for photos, videos and other letters, and to find photos by what they show.
4. Close the window whenever you like. Namakaran carries on near the clock and names new files within seconds after they arrive, also in folders inside the chosen one. To stop it, right-click its icon and choose **Quit**.

**Renamed** shows every old and new name, with Undo for one file or a whole round. A file that got its old name back is never touched again. **Copies** lists files with exactly the same content.

**Look again** goes through your folders right away, tells you what it found, and gives files that could not be named another try.

### Rename one file with a right-click

Right-click a photo, video, PDF or document in File Explorer and choose **Rename with Namakaran**. On Windows 11 it is under **Show more options** (or press `Shift` + `F10`). You can select several files. The file can be in any folder, not only the ones Namakaran watches.

A badly named file gets its new name at once. If the old name was fine already, or Namakaran is not sure, its window opens and you decide. **Renamed** can undo it. On a folder the menu says **Name the files in here with Namakaran**.

Settings has a switch for the menu. The version without installing adds it only when you turn that switch on.

### Search

**Search** is the first page. Type any of these, also together, such as `Ravi goa 2026`:

- a name or any word printed in a paper
- the kind of paper: `income certificate`, `aadhaar`, `10th class memo`
- a town, state or country where a photo was taken
- a month or year
- what a photo shows, in English: `beach`, `dog`, `birthday cake`

Click a file to see its picture, date, place, people, words and how long it is valid. A paper that has run out is marked in red.

**People.** Faces that are in more than one photo show up at the top. Click one and add a name once. From then on that name finds all their photos, and new photos get it in their file name: `Teja standing on beach in Calangute Goa 2026-04-12.jpg`. Faces and names stay on your computer, and one switch in Settings deletes them all.

**The same person twice?** The **People** tab shows two faces that look alike and asks: **Same person**, **Different** or **Not sure**. You can also choose **Merge people** and click everyone who is the same person, for example a child photo and a photo of today. Every answer can be undone, and later you can take a face out again: click the person and choose **Take out**. If a face was matched wrongly in one photo, open the photo and choose **Not them**.

**Your own names for papers.** If you call a paper something else, such as "10th Class Short Memo", open it and choose **Name papers like this**. Namakaran remembers the words printed on it and gives the next ones that name, with the person and the date.

## The local AI

Qwen3.5-0.8B (Apache 2.0) on llama.cpp (MIT). Of the three small models tested, it gave the best names for its size. On a Core Ultra 5 laptop without using the graphics chip, a photo takes about 2 seconds. It uses about 1.1 GB of memory while it works and closes 45 seconds after the last file; the app itself uses about 40 MB.

It waits when the laptop is on battery or has less than 900 MB of free memory. **Continue anyway** overrides that.

Four smaller models find photos by what they show, and tell people apart: CLIP ViT-B/32 (MIT), YuNet (MIT) and SFace (Apache 2.0), on ONNX Runtime (MIT). They need about 0.3 seconds and 350 MB of memory for a photo. The idea comes from [Immich](https://github.com/immich-app/immich), which needs a server; these run in the app.

Most documents never need it: the words in photos and scans are read by the text recognition built into Windows, and simple rules recognise about 50 kinds of documents.

## What it never does

- It never sends files or names anywhere. It uses the internet for two things only: the AI, when you press Download, and new versions of Namakaran, which it looks for on GitHub once a day. You can switch that off in Settings. Every download is checked against its checksum.
- It never overwrites. If a name is taken, it adds a number.
- It never deletes. The one exception is yours: **Recycle** in Copies moves exact copies to the Recycle Bin, after comparing each one with its original again.
- It never changes a file's content, type or folder.
- It never touches code projects, installed programs, hidden files or unfinished downloads.
- It never opens OneDrive files that are not on your disk, because that would download them. Those keep their names.

## Limits

- A model this small makes mistakes. It sees scenes, animals and larger things well. Small things that someone wears, such as a cap, it often misses; a search such as `Teja cap` therefore shows all photos of Teja, the best match first.
- WhatsApp removes the place and the date from photos it sends. Such a photo has no place, and its date comes from the file name.
- Always check the validity in the paper itself. It is read from the scan, and a scan can be misread.
- Windows reads text only in the languages installed for your user account. Add one in Windows Settings, under Language.
- Old `.doc`, `.xls` and `.ppt` files cannot be read. They wait in **To check** for a name from you.
- A video is named from one frame.

## Coming from version 1

Version 1 moved files into a library. Version 2 does not. Install this version over the old one: your folders and history carry over, and **Renamed** can still undo old moves. Folders from version 1 start with **Rename without asking** off.

## How it is built

| Folder | Job |
|---|---|
| `main.go` | Starts the app, tray icon |
| `internal/engine` | Index, scan, copies, the naming queue, renames, undo |
| `internal/classify` | Which names are bad, document types, dates, new names. Add your own types in `types.go` |
| `internal/extract` | Reads files in separate helper processes, so a broken file cannot crash the app. `look.ps1` uses Windows' own text recognition |
| `internal/ai` | Downloads the models, and runs the one that names files |
| `internal/vision` | Fingerprints of photos, faces and words for the search |
| `internal/place` | The nearest town to a position, from a list inside the app |
| `internal/update` | Finds, checks and starts new versions |
| `internal/fetch` | Downloads a file and checks its checksum |
| `internal/server` | Local backend for the screen, on `127.0.0.1` only |
| `internal/sys` | Windows-specific code |
| `web` | The screen: plain HTML, CSS and JavaScript |
| `installer` | The setup program, and `smoke.py`, which installs, updates and removes it on GitHub's Windows computers |

Go 1.27 and SQLite, no CGO and no Node.

    go test ./...
    go build -trimpath -ldflags "-s -w -H=windowsgui" -o Namakaran.exe .

`./build.sh` makes the setup program and the zip in `dist` (it needs NSIS and zip, so Linux or WSL). To publish a version, change `version` in `main.go`, commit, and push a tag with the same number, such as `v2.1.0`. GitHub then builds it, tries it on Windows and puts it on the releases page.

`THIRD_PARTY.txt` holds the licences of the libraries inside the app. Keep it with the `.exe` if you share it.

## License

Namakaran is free to use, change and share under the [MIT License](LICENSE).
