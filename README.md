# Beeruva

A small Windows app that keeps folders tidy. It finds copies, gives unclear files proper names, sorts them into folders and finds them again. Everything runs on your computer.

"Beeruva" (బీరువా) is Telugu for the steel almirah where families lock away their important papers.

It was called Sardu at first. If you used it under that name, quit the old app and open this one: your settings, history and sorted files carry over.

## Use it

1. Run `Beeruva.exe`. It is not code-signed, so Windows may warn you: choose **More info**, then **Run anyway**.
2. Pick a folder, such as Downloads.
3. **Ready to move** lists what Beeruva is sure about, and **Needs a look** lists the rest. Select a file to see why, open it, or change its name and folder.
4. Press **Move files**. Nothing moves before that, and **History** can undo any move.
5. Closing the window leaves Beeruva in the tray near the clock. To stop it, right-click the icon and choose **Quit**.

Sorted files go to `C:\Users\<you>\Beeruva Library`. You can change that in Settings.

## Local AI (optional)

Beeruva works without AI. Its built-in rules recognise about 50 kinds of documents. A small model helps to name the rest, such as "Wedding guest arrangements for Kavya".

    powershell -ExecutionPolicy Bypass -File setup-ai.ps1

Or, if you already use Ollama: `ollama pull qwen3.5:0.8b`. Then pick the model in **Settings > Local AI**. It needs about 1.3 GB of free memory while it works, and closes itself afterwards.

The AI writes names only. Models this small chose wrong folders too often in testing, so the rules choose folders.

## What it never does

- It never sends files or names anywhere. The app only connects to `127.0.0.1` (your own computer), and Ollama's cloud models are hidden.
- It never deletes files. Copies go to a `_Duplicates` folder that you can check.
- It never overwrites. If a name is taken, it adds a number.
- It never touches code projects, installed programs, hidden files or unfinished downloads.
- It never opens OneDrive files that are not on your disk, because that would download them.

## Limits of version 1

- Scanned PDFs and photos of documents have no readable text, so Beeruva cannot recognise them yet (OCR is the next step).
- Old `.doc`, `.xls` and `.ppt` files are sorted by name only.
- Search uses words plus common synonyms (cv = resume, bill = invoice). It does not use AI.

## How it is built

| Folder | Job |
|---|---|
| `main.go` | Starts the app, tray icon |
| `internal/engine` | Index, scan, copies, suggestions, moves, undo, search |
| `internal/classify` | Document types, dates and names. Add your own types in `types.go` |
| `internal/extract` | Reads files in a separate helper process, so a broken file cannot crash the app |
| `internal/ai` | Talks to the local model |
| `internal/server` | Local backend for the screen |
| `internal/sys` | Windows-specific code |
| `web` | The screen: plain HTML, CSS and JavaScript. Follows the ideas in Apple's Human Interface Guidelines, with its own colours and icons |

Go 1.27, SQLite with full-text search, no CGO and no Node.

    go test ./...
    go build -trimpath -ldflags "-s -w -H=windowsgui" -o Beeruva.exe .

From Linux or macOS, add `GOOS=windows GOARCH=amd64 CGO_ENABLED=0` before `go build`.

`THIRD_PARTY.txt` holds the licences of the libraries inside the app. Keep it with the `.exe` if you share it.
