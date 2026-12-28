# Vaalue

A fast, native Windows desktop companion for **Path of Exile 2** combining:

- **Interactive In-Game Price Checker (`Ctrl+D`)** — Pre-warmed WebView2 overlay anchored near your cursor over borderless-windowed PoE2, with `Ctrl+Alt+C` mod tier & open-affix parsing, smart auto-filters, outlier-resistant median estimates, price-cluster histograms, **hover-to-inspect side-by-side roll comparison cards**, Session Loot History, and direct **Open on Trade Website** actions.
- **Ritual Favours Price Overlay (`F6`)** — Captures your open Ritual Favours window in borderless-windowed PoE2 and displays unit price badges directly over eligible items (currency, omens, and uniques).
- **Rate-Limit-Friendly Architecture** — 10-item batch fetching, 60-second query cache, and a live **API Rate-Limit HUD** covering all sliding windows (including 6-hour limits).
- **Market Discovery** — Live exchange rates (`web.poecdn.com` in-game rates and on-demand trade-site checks), 7-day unique trends from `poe2scout.com`, and curated crafting-base presets.

Vaalue never injects into or reads the game's memory. In-game price checking uses the standard `Ctrl+Alt+C` clipboard copy while PoE2 is focused, and Ritual Favours uses standard screen capture on demand.

## Build

Requires Go 1.26+ on Windows (with WebView2 runtime, pre-installed on Windows 10/11).

```sh
go build -tags desktop,production -ldflags "-H windowsgui" -o vaalue.exe ./cmd/vaalue
go test ./...
```

## Quick Start

No Path of Exile login or manual configuration is required:

1. Launch `vaalue.exe` (optional flag: `-config path.toml`; logs write to `vaalue.log`).
   - On first run, Vaalue automatically creates a clean default `config.toml` next to the app.
   - Public price checking works immediately in **Public Guest Mode** using Windows' built-in Edge WebView2.
2. *(Optional)* To use your own account's higher GGG trade rate limits (or search private leagues), open **Settings → Trade Connection** and click **Sign in to Path of Exile**:
   - Sign-in runs locally inside Windows' built-in Edge WebView2 directly against `pathofexile2.com` (GGG's official OAuth 2.1 API does not include a Trade Search scope), with the live HTTPS URL displayed in the Trade Browser title bar so you can verify the domain.
   - Vaalue never reads passwords, never accesses external browser profiles, and never writes account credentials to `config.toml`. Click **Log out** at any time to delete all Trade Browser cookies and site storage and return to Public Guest Mode.

## In-Game Price Checker

- Hover any item in borderless-windowed PoE2 and press **`Ctrl+D`** (configurable in **Settings → Price Checker & Overlay**, strictly gated to when PoE2 is the foreground window so `Ctrl+D` in browsers/editors is untouched).
- Hover any returned listing row to expand the **side-by-side Item Comparison Card** showing every roll delta (`+`/`-`/`=`), extra mods, and mods missing from that listing (zero extra API calls).
- Use **Pin** to keep the overlay open while clicking outside, **`Esc`** to dismiss back to PoE2, or **Trade Website ↗** to cross-check on `pathofexile2.com`.
- Open the **Price Check** tab in the main window for manual clipboard/text checks and your running **Session History** loot total.

## Keyboard Shortcuts

| Key | Action |
|---|---|
| `Ctrl+D` | Price check hovered item in PoE2 |
| `F6` | Scan Ritual Favours window in PoE2 |
| `F5` | Quick `/hideout` in PoE2 |
| `↑` / `↓` | Step Price Check listings & compare |
| `E` | Open `config.toml` in Notepad++ (or configured editor) |
| `R` | Reload `config.toml` now |
| `?` | Show / hide shortcuts modal |
| `Esc` | Close dialog / dismiss overlay |

## License

Licensed under the [PolyForm Noncommercial License 1.0.0](LICENSE) — free for personal and noncommercial use.
