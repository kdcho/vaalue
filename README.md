<div align="center">

<img src="assets/icon.png" alt="Vaalue logo" width="112">

# Vaalue

**Price check items without leaving Path of Exile 2.**

A free Windows companion app with an in-game price checker, Ritual prices and a market overview.

[![CI](https://github.com/kdcho/vaalue/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/kdcho/vaalue/actions/workflows/ci.yml)
![Status: stable](https://img.shields.io/badge/status-stable-2ea44f)
![Platform: Windows 10 and 11](https://img.shields.io/badge/platform-Windows%2010%20%7C%2011-0078d4)
[![License: PolyForm Noncommercial](https://img.shields.io/badge/license-PolyForm%20Noncommercial-b48b41)](LICENSE)

[**Download**](https://github.com/kdcho/vaalue/releases/latest) · [Features](#features) · [Install](#install) · [FAQ](#faq) · [Report a bug](https://github.com/kdcho/vaalue/issues)

<img src="docs/images/price-check-overlay.png" alt="Price check overlay with an estimated price, filters, trade listings and a comparison with one listing" width="760">

</div>

## Status

Vaalue is **stable and actively maintained**.

| | |
|---|---|
| **Works on** | Windows 10 and 11, with the Steam or standalone version of PoE2 |
| **Display mode** | Borderless Windowed or Windowed. Overlays can't appear over exclusive fullscreen. |
| **Game language** | English |
| **PoE account** | Not needed. Signing in is optional. |
| **Linux** | Planned, see [Roadmap](#roadmap) |

## Features

### Price check any item

Hover an item in the game and press `Ctrl+D`. An overlay opens next to your cursor.

- **Price estimate** based on current listings, with outliers such as price fixers filtered out.
- **Filters filled in for you** from the item's stats. Adjust them, then search.
- **Side-by-side comparison:** hover a listing to see which rolls are better, worse or missing compared to your item.
- **Trade Website** opens the same search in your browser.

Unique items are searched right away. For everything else you choose the filters first, which saves your trade site request limit.

### See what Ritual rewards are worth

Open the Ritual Favours window and press `F6`. Vaalue puts a price on each currency item, omen and unique, and dims the cheap ones.

<img src="docs/images/ritual-prices.png" alt="Ritual Favours window with a price on every item" width="560">

### Check items in the main window

Paste an item's text into the **Price Check** tab to check it outside the game. The session history keeps the items you checked before.

<img src="docs/images/price-check-tab.png" alt="Price Check tab with session history, price estimate, filters and listings" width="760">

### Follow the market

The **Market** tab shows unique item prices with 7-day trends, roll ranges and ready-made searches for popular crafting bases. Exchange rates for Divine, Exalted and Chaos Orbs are always visible at the top.

<img src="docs/images/market.png" alt="Market tab with unique item prices, trends and roll ranges" width="760">

### Themes

Choose between four visual styles, each in dark and light. Vaal in dark mode is the default, and the feature screenshots above use Obsidian in light mode. Text size can be changed too.

| Style | Dark | Light |
|---|---|---|
| **Vaal** | <img src="docs/images/styles/vaal-dark.png" alt="Vaal style in dark mode" width="360"> | <img src="docs/images/styles/vaal-light.png" alt="Vaal style in light mode" width="360"> |
| **Obsidian** | <img src="docs/images/styles/obsidian-dark.png" alt="Obsidian style in dark mode" width="360"> | <img src="docs/images/price-check-tab.png" alt="Obsidian style in light mode" width="360"> |
| **Glass** | <img src="docs/images/styles/glass-dark.png" alt="Glass style in dark mode" width="360"> | <img src="docs/images/styles/glass-light.png" alt="Glass style in light mode" width="360"> |
| **Quiet** | <img src="docs/images/styles/quiet-dark.png" alt="Quiet style in dark mode" width="360"> | <img src="docs/images/styles/quiet-light.png" alt="Quiet style in light mode" width="360"> |

<sub>The main window screenshots use example data. In the Ritual screenshot, the prices from Vaalue's scan were added afterwards, because the overlay doesn't appear in screen captures. Seller names are removed.</sub>

## Install

Choose the option you prefer. Both give you the same app.

### Option 1: Download

1. Download `vaalue.exe` from the [latest release](https://github.com/kdcho/vaalue/releases/latest).
2. Put it in its own folder, for example `Documents\Vaalue`. Vaalue saves its settings next to the `.exe`, so avoid `Program Files`.
3. Start `vaalue.exe`.

The `.exe` is not code-signed, so Windows may warn you about an unknown publisher. To check that your download is intact, run this in PowerShell in the same folder and compare the result with `vaalue.exe.sha256` from the release:

```powershell
Get-FileHash .\vaalue.exe -Algorithm SHA256
```

### Option 2: Build it yourself

Don't want to trust an `.exe` from the internet? Read the code and build it yourself. You need [Git](https://git-scm.com/downloads) and [Go 1.26 or newer](https://go.dev/dl/).

```powershell
git clone https://github.com/kdcho/vaalue.git
cd vaalue
go build -tags "desktop,production" -ldflags "-H windowsgui" -o vaalue.exe ./cmd/vaalue
.\vaalue.exe
```

Vaalue uses the Microsoft Edge WebView2 runtime. Windows 10 and 11 normally have it already. If not, [get it from Microsoft](https://developer.microsoft.com/microsoft-edge/webview2/).

## Your first price check

1. Start Vaalue. A short setup lets you pick a look, your hotkeys and the price checker options.
2. In PoE2, set the display mode to **Borderless Windowed**.
3. Hover an item and press `Ctrl+D`.
4. Adjust the filters if you like, then click **Search**.
5. Press `Esc` to return to the game, or **Pin** to keep the overlay open.

<img src="docs/images/first-start-setup.png" alt="First-start setup with a choice of visual style, color mode and text size" width="760">

You can run the setup again under **Settings → Appearance & General**.

## Hotkeys

**In the game.** These only work while PoE2 is the active window, and you can change them in the settings.

| Key | Action |
|---|---|
| `Ctrl+D` | Price check the hovered item |
| `F6` | Show prices in the Ritual Favours window |
| `F5` | Travel to your hideout (types `/hideout` in chat) |

**In Vaalue**

| Key | Action |
|---|---|
| `↑` / `↓` | Step through listings and compare |
| `Esc` | Close the overlay or a dialog |
| `E` | Open `config.toml` in your editor |
| `R` | Reload `config.toml` |
| `?` | Show all shortcuts |

## Privacy and safety

**How it works with the game**

- Vaalue does not read or change the game's memory or files, and does not inject anything into it.
- It does send key presses to PoE2, but only when you press a hotkey: the game's own item copy shortcut for a price check, and the `/hideout` chat command.
- Ritual prices come from a screenshot of the game window that is read on your PC. If you turn on auto-detect, Vaalue checks the window regularly while PoE2 is active. This is off by default.
- Vaalue is a third-party tool and is not approved by Grinding Gear Games. Use it at your own risk.

**Signing in is optional**

- Without an account, Vaalue searches as a guest.
- Signing in can give you higher request limits and access to private leagues. You sign in on the official Path of Exile website, in a window that shows the address.
- Vaalue never reads your password and never writes login data to its config file. **Log out** deletes the session.

**Services it contacts**

| Service | Used for |
|---|---|
| `pathofexile2.com` | Trade searches, item data and trade site exchange rates |
| `pathofexile.com` | Only if you sign in |
| `web.poecdn.com` | In-game exchange rates and item icons |
| `poe2scout.com` | Unique prices, trends and Ritual prices |

Settings, history and logs stay on your PC.

## FAQ

<details>
<summary><b>Windows or my antivirus warns me about the file. Is it a virus?</b></summary>

New programs without a code signature often trigger warnings, and apps with global hotkeys and overlays can look suspicious to scanners. You don't have to take our word for it: you can read all of the code here, releases are built from it by GitHub Actions, and you can [build it yourself](#option-2-build-it-yourself).

</details>

<details>
<summary><b>The overlay doesn't show up.</b></summary>

- Set PoE2 to **Borderless Windowed**.
- Click into the game first. Hotkeys only work while PoE2 is the active window.
- Check under **Settings → Price Checker** that the overlay is turned on.
- If PoE2 runs as administrator, start Vaalue as administrator too.

</details>

<details>
<summary><b>A hotkey does nothing or clashes with another program.</b></summary>

Pick another key under **Settings → In-Game Hotkeys**. Other trade tools often use `Ctrl+D` as well.

</details>

<details>
<summary><b>It says I have to wait before searching again.</b></summary>

The trade site limits how many searches you can make, and Vaalue respects that. Wait a moment, or sign in for higher limits.

</details>

<details>
<summary><b>No prices appear in the Ritual window.</b></summary>

Make sure the Favours window is fully visible and the game is in English. Only currency items, omens and uniques get a price. The first scan can take longer, because prices and icons are downloaded first.

</details>

<details>
<summary><b>How do I update or uninstall it?</b></summary>

To update, close Vaalue and replace `vaalue.exe` with the new version. Your settings are kept.

To uninstall, click **Log out** if you signed in, then delete the folder. Trade session data is stored separately in `%LocalAppData%\Vaalue`, which you can delete too.

</details>

## Roadmap

- **Linux support** is planned. There is no release date yet.

## Feedback and contributing

- **Found a bug or have an idea?** [Open an issue](https://github.com/kdcho/vaalue/issues). For bugs, describe what you did, what happened and which Windows version you use. `vaalue.log` next to the `.exe` can help, but check it for personal details before you share it.
- **Want to change something?** Pull requests are welcome. For larger changes, please open an issue first.

Run these checks before you open a pull request:

```powershell
go vet ./...
go test ./...
```

To use a different config file, start Vaalue with `-config path\to\config.toml`. All options are explained in [`config.example.toml`](config.example.toml).

## License and credits

Vaalue is source-available under the [PolyForm Noncommercial License 1.0.0](LICENSE). You can use, change and share it for free for noncommercial purposes. Commercial use is not allowed.

Built with [Go](https://go.dev) and [Wails](https://wails.io). Market data comes from [poe2scout](https://poe2scout.com).

Vaalue is a fan project and is not affiliated with or endorsed by Grinding Gear Games. Path of Exile is a trademark of Grinding Gear Games.
