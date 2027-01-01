# LanFerry

English · [简体中文](README.zh-CN.md)

Share text, images, and files between devices on the same local network. Run LanFerry on one computer, then connect from a phone, tablet, or another computer using a browser. Files stay on the host. The web interface and QR code generator work offline.

The macOS app and web interface use the Chinese name **近传**. The interface is currently in Simplified Chinese.

## Quick start

1. Start the host on your computer. On macOS, open **近传** in Applications. Windows and Linux hosts can run the standalone server.
2. Scan the QR code on the host page or enter the LAN address and six-digit pairing code in a browser.
3. Paste text or an image, drop files, or choose a folder. Connected devices see new items in the shared history within a few seconds.

The host uses TCP port 8787 by default and switches to an available port if necessary. Use the address shown on the host. Keep the local administration link private.

## Features

- Send up to 100,000 Unicode code points per message and up to 10 GB per file.
- Preview images, audio, and video. Select multiple items to download a ZIP with the folder hierarchy preserved.
- Search the shared history, rename devices, revoke access, or remember a trusted browser for 30 days.
- Keep records until manually deleted or automatically remove them after one hour, one day, or one week.
- On macOS, use the **⇄** menu for QR pairing, recent transfers, clipboard sharing, notifications, automatic saving, and launch at login.

## Privacy

Use only on trusted networks. Transfers use unencrypted HTTP. Every connected browser can read all retained items, including those from previous sessions. Do not expose the port to the public internet. Reset the pairing code to revoke guest sessions and trusted browsers.

The shared history has a 20 GB capacity and a 500-item limit. Deleting an item does not remove copies already downloaded or saved elsewhere.

## Build from source

The server uses the Go standard library and embeds the web assets. Use Go 1.26.12 or later.

```sh
go test ./...
go run . -port 8787
```

The macOS menu bar app uses Swift and AppKit. Run the build scripts on a Mac with Xcode Command Line Tools installed.

```sh
bash build.sh       # Universal macOS 13+ app and ZIP
bash portable.sh    # Windows x64 and Linux x64 / ARM64 servers
```

The macOS build is ad hoc signed and has not been notarized by Apple. See the [QR library notice](web/NOTICE.txt) for third-party licensing.

---

Made by [Celswin](https://github.com/Celswin)
