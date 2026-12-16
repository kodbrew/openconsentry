## Unreleased

- Documents have a `category` (`consent`, `contract` or `notice`; `consent` when missing), a `publicUrl` and, from `getDocument`, the `versions` in effect.
- `ConsentClient.getDocument` and `documentUrl`; `openDocument` shows one document in the gate's reader, read-only, and adds it to `client.openedDocuments`.
- `ConsentClient.recordClickwrap` accepts the gate's pending contracts and notices with a `presentation` (`method`, `action_label`, `surface`, `opened_documents`); it throws `ConsentRequiresExplicitException` and sends nothing when consent documents are pending. `record` takes an optional `presentation`. Helpers `clickwrapDocuments` and `explicitDocuments`.
- A disabled button is grey in every accent (`#e5e5ea` / `#636366` light, `#3a3a3c` / `#aeaeb2` dark), no longer the accent at half opacity.
- **Read** on a document card is an outlined button, 44 pt tall; **Read again** keeps a 44 pt target.
- The reader's text follows the app `Theme` brightness, like the gate, instead of the phone's setting.
- An error thrown by the token provider is retried only when it is a network error or a timeout.

- Dark mode: the default accent is the lighter tint `#7d9fff` (at least 4.5:1 on dark surfaces); `#1f4fd1` stays in light mode. A custom `accentColor` is used as given, and the text on it is white or near-black by contrast.

## 0.1.0

- First release.
- `ConsentClient`: `checkGate`, `record`, `withdraw` and `status` with a client token or a token provider.
- `ConsentGate` widget: required and optional documents, a reader that unlocks the box at the end of the text, English and Turkish labels.
