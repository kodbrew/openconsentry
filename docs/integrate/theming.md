---
description: Colours, corner radius and font of the ready-made consent screens, from the panel or from your code, and the scroll-to-the-end setting.
---

# Theming the consent UI

The ready-made consent screens of the SDKs (the gate and the document reader) use ten **tokens**: eight colours per mode, a corner radius and a font. Every other colour is derived from them by the same rules on every platform, so a theme looks the same on the web, on Android, on iOS and in Flutter.

You can set any subset of the tokens, in two places:
- in the panel, for every app of the workspace (**Settings → Appearance**);
- in your app's code, per platform (see [Per platform](#per-platform)).

## In the panel

Open **Settings → Appearance**. Publishers and admins can change it; everyone else sees it read-only.
- **Light colours** and **Dark colours**: one field per colour token. An empty field uses the default shown in it; the small cross puts a field back to the default.
- **Corner radius**: a slider from 0 to 24.
- **Font**: the name of a font family. The app must have this font; we never download fonts.
- **Reset to defaults** empties every field; **Save** stores the change.

The **Preview** on the right draws the ready-made gate with your values, in light or dark and in English or Turkish, using the same rules as the SDKs. Read and the checkboxes work in it, and nothing is recorded. Contrast warnings appear under the colours (see [Contrast](#contrast)). Each saved change is written to the audit log as `workspace.appearance_changed` with the keys that changed.

## Tokens and defaults

| Token | Light default | Dark default | Used for |
| --- | --- | --- | --- |
| `accent` | `#0E7A6D` | `#3FB9A7` | primary button, ticked box, links, focus ring, reading progress |
| `accent_foreground` | `#FFFFFF` | `#0E1222` | label and tick on `accent` |
| `background` | `#F5F6F8` | `#0E1222` | page or dialog ground |
| `surface` | `#FFFFFF` | `#151A2E` | cards, footer bar, reader |
| `text` | `#18203A` | `#E8EBF3` | titles, body, checkbox labels |
| `secondary_text` | `#596178` | `#9AA2B7` | intro, hint, version line, badge, progress, disabled label |
| `border` | `#7A8297` | `#66708C` | outlines of controls (checkbox, Read button, disabled Continue) |
| `error` | `#B4233C` | `#F0758A` | error text, icon and banner |
| `corner_radius` | 8 | 8 | cards and buttons; dialogs get `r + 4`, checkboxes and badges `clamp(r / 2, 2, 6)` |
| `font_family` | system font | system font | every text style |

Colours are `#RRGGBB`. `corner_radius` is a number from 0 to 24, in dp, pt or px (the platform's unit). `font_family` is a font family name of at most 100 characters (letters, digits, spaces, dots, dashes and underscores).

These are the names in the panel, in the API and in `sdk/theme-vectors.json`: every key is snake_case. In code, each SDK uses its platform's names for the same tokens (`accentForeground`, `secondaryText`, `cornerRadius`, `fontFamily` in TypeScript, Kotlin, Swift and Dart); see your platform's page.

When you set `accent` without `accent_foreground`, the foreground is chosen for you: white or Night (`#0E1222`), whichever contrasts more with the accent, or black if neither reaches 4.5:1.

### Derived colours

These are computed from the tokens, never set directly. `mix(a, b, t)` mixes two colours per sRGB channel (`t = 0` gives `a`); `firstMix` tries `t = 0, 0.1, … 1` and takes the first colour that reaches the contrast on every ground.

| Derived | Rule |
| --- | --- |
| `accent_pressed` | `mix(accent, shade, 0.15)`, where `shade` is black when the foreground is lighter than the accent, otherwise white |
| `accent_text` (links, "Read again") | `firstMix(accent, text, [surface, background], 4.5)` |
| `accent_line` (focus ring, progress, edge of accent fills) | `firstMix(accent, text, [surface, background], 3)`. When it differs from `accent`, filled buttons and ticked boxes get a 1 px `accent_line` edge |
| `disabled_fill` | `mix(surface, text, 0.08)` |
| `subtle_fill` (badge, locked checkbox, skeleton, table header) | `mix(surface, text, 0.05)` |
| `divider` (card outlines, separators) | `mix(surface, border, 0.4)` |
| `error_surface` | `mix(surface, error, 0.08)` |
| `scrim` (behind dialogs) | `text` at 40 % when the background is light, otherwise black at 60 % |

So a bright brand colour still works: the button keeps your colour with a dark label, links turn into a darker shade of it, and the focus ring and edges stay readable. The repository's `sdk/theme-vectors.json` lists input themes and the exact colours every SDK derives from them; each SDK's tests and the panel's check against it.

## Which value wins

Per token, the first that is set:
1. the value set in your app's **code**;
2. the value from the **panel** (the workspace's Appearance);
3. the OpenConsentry **default**.

The levels are merged token by token, not as whole objects. If the panel sets the accent and the radius and your code sets only the accent, the screen uses your code's accent and the panel's radius.

One exception: `accent` and `accent_foreground` are a pair. The accent wins per token as above, but the foreground is taken only from the level that gave that accent or a higher one; if none of them sets it, it is computed from the accent (see above). So if your code sets only the accent, the panel's `accent_foreground` is ignored and a readable foreground is computed for your accent; if your code sets only `accent_foreground`, it is used with the accent in effect. The pressed colour, links, the focus ring and the reading progress are always derived from the accent in effect.

The server sends the panel's values with every gate check and every `GET /v1/client/documents/{key}` as `theme`, with only the keys that are set:

```json
"theme": {
  "light": { "accent": "#2563EB" },
  "dark": { "accent": "#4C7EED", "surface": "#10162A" },
  "corner_radius": 12,
  "font_family": "Inter"
}
```

With nothing set it is `"theme": {}`. There is no separate request: the theme arrives with the gate, so a panel change shows on the next check.

## Fonts

We never download fonts. A font family name, from the panel or from your code, is used only if the app already has that font: bundled with a mobile app, or loaded by your web page. If it is missing, the SDK uses the system font and logs one warning in debug builds. Leave it empty to use the system font.

## Contrast

The client's colours are never changed; only the derived colours adapt. Each theme is checked against these minimums:

| Check | Minimum |
| --- | --- |
| `accent_foreground` on `accent` | 4.5:1 |
| `text` on `surface` and on `background` | 4.5:1 |
| `secondary_text` on `surface`, `background`, `disabled_fill` and `subtle_fill` | 4.5:1 |
| `border` on `surface` and on `background` | 3:1 |
| `error` on `surface` and on `error_surface` | 4.5:1 |

- In the panel, a failed check shows as a warning under the colours. It never stops you from saving.
- In debug builds, each SDK logs one warning per failed check when the theme resolves, for example `[OpenConsentry] theme: accent_foreground on accent is 2.15:1, needs 4.5:1`. Release builds stay silent and draw what was given.
- Every SDK exports the check (`OpenConsentryTheme.validate()`), so you can assert it in your own tests.

## Scrolling to the end

By default a document's checkbox unlocks as soon as the customer has opened the document. A gate can instead ask the customer to scroll to the end of the text first: turn on **Require scrolling to the end before accepting** on the gate's page in the panel. The gate check returns the setting as `require_scroll_to_end`.

Your app decides in the end: the SDKs' `requireScrollToEnd` option overrides the gate's setting for one screen. When scrolling is required, the reader's footer says "Scroll to the end to accept" and turns into "Accept" at the end; screen readers count reaching the last element as the end. The server records what happened; it does not enforce scrolling.

The SDKs send what happened with the decision, in the [presentation](../reference/api.md#presentation):

```json
"presentation": {
  "method": "explicit",
  "opened_documents": ["terms", "privacy"],
  "scrolled_documents": ["terms"],
  "scroll_required": true
}
```

- `scrolled_documents` lists the documents whose end the customer reached. Each must also be in `opened_documents` (400 otherwise).
- `scroll_required` is the rule that applied on that screen.

Each document's event then stores `document_scrolled_to_end` and `scroll_required`, each only when it was sent, and they go into the event's hash. The evidence view says it in plain words, for example:

> Explicit choice. Terms of use opened, read to the end (required).

Events recorded without these fields keep their hashes exactly as before.

## Per platform

Each SDK takes the tokens in its own idiom. The `accentColor` parameter of the earlier SDK versions has been removed from every SDK: set the `accent` token of each mode instead.

### React

See the platform page: [React](../sdk/react.md).

### React Native

See the platform page: [React Native](../sdk/react-native.md).

### Android

See the platform page: [Android](./android).

### iOS

See the platform page: [iOS](./ios).

### Flutter

See the platform page: [Flutter](./flutter).
