# Documents and versions

A **document** is a legal text that lives a long time: "Terms of use", "Privacy notice", "Marketing consent". It has a key that your code and gates refer to (`terms`), a display name, and a free-text kind label. The text itself lives in **versions**.

## Categories

Every document has a **category**, which decides how a customer may accept it:
- **Consent**: explicit consent, such as marketing messages or *açık rıza* under KVKK. The customer must decide about it on its own. It can never be accepted with a purchase or sign-up button.
- **Contract**: terms of use, a sales contract. It may be accepted with the button that completes the action ([clickwrap](../integrate/clickwrap.md)).
- **Notice**: a privacy notice (*aydınlatma metni*). It is acknowledged, not consented to, and may also be shown through clickwrap.

A new document is consent until someone chooses otherwise, and so is every document that existed before categories did. While any document's category has not been confirmed, the panel shows a reminder at the top of every page that links to those documents. Choosing a category, even keeping consent, confirms it.

Only publishers and admins can set the category, and every change is written to the audit log (`document.category_changed`). The kind label stays free text; it does not change what the server allows.

## The life of a version

<VersionLifecycle />

- **Draft.** A document has at most one draft. Starting a draft copies the latest version's texts, so you edit rather than retype. Editors can save drafts as often as they like.
- **Publish.** A publisher freezes the draft. From then on its text, in every language, can never change; database triggers enforce this, not just the app. Publishing records who published it and when.
- **Effective date.** "Now" or a future time, at most 10 years ahead. A newer version must take effect after the previous one. A past date is only for the texts an earlier system showed, so their [imported decisions](../guide/import.md#past-effective-dates) can keep their real dates, and only while no decision about the document has been recorded in OpenConsentry. The publication time (`published_at`) always comes from the server clock, and a version whose effective date is more than a minute before it is marked **backdated** in the panel, the API, exports and the audit log. Until its date, a published version is **scheduled**, and customers keep being asked about the version in effect.
- **In effect.** The newest published version whose date has passed. Gates ask customers to accept this one.
- **Superseded.** Older published versions stay forever. Evidence points at them, and you can still read and compare them.

There is no "edit a published version". A correction is a new version. That is the point: a customer accepted exactly that text, and the record must keep meaning that.

## Two people editing

Every draft has a revision number. Saving sends the revision you started from; if someone else saved in between, you get `stale_revision` and the panel asks you to reload instead of silently overwriting their work. Publishing checks the revision too, so you publish exactly the text you reviewed.

## Languages

A workspace has a default language and optional others. A version holds one title and text per language.

- **Publishing needs the default language.** The default-language text must be filled in. Other languages are optional, and any language present must not be empty.
- **Fallback.** A customer who asks for a language the version doesn't have gets the default-language text. The evidence records which language was actually shown.
- **Language variants.** `tr-TR` and `tr` are treated alike; only the first two letters count.

## Machine translation

An editor can have a language of the draft translated by DeepL or ChatGPT (OpenAI). The panel offers it on an empty language ("Translate from Turkish with DeepL") and in the editor toolbar ("Translate from Turkish…") for a language that already has text, after asking before it replaces that text.

- **What is sent, and where.** The title and the cleaned text of the default language, as they are in the draft, go to the provider the editor picks, together with the two language codes. Nothing else: no customer, consent, evidence or workspace data, and no names or emails of panel users. The first translation in a browser session says where the text goes.
- **Nothing is published by the machine.** The translation comes back to the editor and goes into the draft's language like typed text, with the note "Machine translation. Read it carefully before publishing." The draft then saves as usual, and customers see it only once someone publishes the version.
- **The answer is cleaned too.** It goes through the same HTML cleaning as any saved text, so a provider cannot add scripts or other markup.
- **Who may use it.** The server needs at least one provider key ([configuration](../reference/configuration.md#machine-translation)), the workspace must allow it, and the person must be an editor or above. Only an instance admin allows it, per workspace, under **Instance administration**; workspace admins see the setting in **Settings** but cannot change it. Turning it on or off is written to the audit log.
- **Limits.** At most 200 KB of HTML per translation, 30 translations per workspace in 10 minutes, and two minutes per call.
- **Audit.** Every call that sent text is logged as `document.translated` with the provider, the two languages and whether it worked, never the text.

## What text is allowed

When a draft is saved, its HTML is cleaned to a fixed set of tags:
- **Text and structure:** paragraphs, line breaks, headings up to h4, bold, italic, underline, strikethrough, lists, quotes, code, sub- and superscript, highlight, tables.
- **Links:** `http`, `https`, `mailto` and `tel` only. They open in a new tab without a referrer.

Scripts, styles, images, iframes, event handlers and anything else are removed. That makes it safe for the SDKs to show the text as HTML, in a page or in a mobile WebView.

## Placeholders

::: v-pre
A version's text can contain placeholders such as `{{price}}`, for a text whose details change per transaction: a sales contract with the product, the price and the billing period. The server alone fills them in: an application sends the values, the server returns the filled-in text with a `render_id` and stores it, the application shows that text byte for byte, and the decision is recorded with the `render_id`. The decision's evidence is a copy of the stored render; the text is never filled in a second time. See [Rendering placeholders](../reference/api.md#rendering-placeholders) and [Evidence](./evidence.md#filled-in-texts).

### The declaration

Each version declares its placeholders in `placeholders`. The declaration is saved with the draft (`PUT …/documents/{id}/draft`) and freezes when the version is published; a new draft starts with the declaration of the version it copies. A save without `placeholders` keeps the draft's declaration, and `{"format_version": 1, "items": []}` removes every placeholder.

```json
{
  "format_version": 1,
  "items": [
    { "name": "price", "type": "money", "required": true, "currencies": ["TRY"],
      "example": { "minor": 149000, "currency": "TRY" } },
    { "name": "period", "type": "enum", "required": true, "options": [
      { "key": "month_3", "labels": { "tr": "her 3 ayda bir", "en": "every 3 months" } } ] },
    { "name": "buyer_name", "type": "text", "personal": true, "max_length": 120 }
  ]
}
```

| Field | Meaning |
|---|---|
| `format_version` | `1`, the formatting rules below. They never change; a new rule gets a new format version. |
| `items` | At most 30 placeholders. |
| `name` | A lowercase letter, then up to 39 lowercase letters, digits or underscores. Unique in the version. |
| `type` | `text`, `integer`, `money`, `date` or `enum`. |
| `required` | A required value must be sent. An optional value that is left out, `null` or (for text) `""` is filled in as an empty string. |
| `personal` | The value is personal data, such as a buyer's name. |
| `example` | Optional. A value of the placeholder's type, for previews; it must be valid like a real value. |
| `max_length` | Text only: 1 to 1000 characters, 200 when left out. |
| `currencies` | Money only: 1 to 20 ISO 4217 codes a value may use. |
| `display` | Money: `standard`. Date: `long` (the default) or `iso`. |
| `options` | Enum only: 1 to 50 options, each a `key` (lowercase letters, digits and underscores, up to 40) and `labels`, the text shown per language (`en`, `tr`). |
| `labels` | Optional. What readers are shown in place of the placeholder, per language: `{"tr": "Alıcı adı", "en": "Buyer name"}`. Only the workspace's languages (of `en` and `tr`), up to 60 characters of plain text with no `{{` or `}}`. A page that shows the template shows `[Buyer name]`, or `[buyer_name]` in a language without a label. Declarations without labels stay valid. |

Answers fill in the defaults, so the stored declaration says everything the formatting depends on. A declaration that breaks these rules is refused with `400 placeholder_declaration_invalid`; `details.field` points at the field (`items[0].currencies[1]`) and `details.name` names the placeholder.

### Values and how they are written

Values are sent when a text is rendered on the server (`POST /v1/documents/{key}/render`). They do not depend on the language; how they are written does.

| Type | Value sent | Turkish | English |
|---|---|---|---|
| `text` | A string | as sent | as sent |
| `integer` | A JSON integer, at most 2^53 either way | `1.490` | `1,490` |
| `money` | `{"minor": 149000, "currency": "TRY"}`, not negative | `1.490,00 TL` | `TRY 1,490.00` |
| `date` | `"2026-12-10"` | `10 Aralık 2026` (`iso`: `2026-12-10`) | `10 December 2026` (`iso`: `2026-12-10`) |
| `enum` | An option's `key` | its `tr` label | its `en` label |

- Money uses the currency's minor units: two decimals for most, none for JPY, three for BHD and KWD. Turkish texts write TRY as `TL` and other currencies by their code after the amount.
- Text may not contain control characters (C0, C1, U+2028, U+2029), invisible format characters (Unicode category Cf: bidirectional controls such as U+202E, zero-width characters, the soft hyphen, U+FEFF) or U+FFFD (also what an unpaired surrogate escape such as `\ud800` turns into), and may not start or end with a space. It is not normalized. Enum labels in the declaration follow the same rules.
- Values are formatted in English and Turkish only, so a version with placeholders can have only those languages.
- Every value is HTML-escaped before it goes into the text, and the text is filled in one pass from left to right: a value that contains markup or `{{name}}` appears as plain text.

The values of one render are a JSON object of at most 4 KB. All problems are reported in one answer, with status 400 and the first applicable code:

| Code | When |
|---|---|
| `placeholder_missing` | A required value is missing. |
| `placeholder_unknown` | A key is not a declared placeholder. |
| `placeholder_invalid` | A value does not fit its type: the wrong JSON type, a control, format or replacement character, surrounding spaces, too long, out of range, a currency not in the list, an impossible date, an unknown option, or a key sent twice (also inside a money object). |

`details` carries `missing` (names), `unknown` (keys), `invalid` (`{name, reason}` objects) and `name`, the first offending name of the reported code. The reasons are `empty`, `not_text`, `control_character`, `format_character`, `replacement_character`, `surrounding_space`, `too_long`, `not_integer`, `out_of_range`, `not_money`, `currency_not_allowed`, `not_date`, `not_option` and `duplicate_key`.

A filled-in text is at most 4 MiB; a larger one is refused with `400 render_too_large` before it is built. An enum value is never rendered as an empty string for want of a label: an option without a label in the requested language is refused (`400 invalid_request`).

### Writing them in the text

A placeholder is written `{{name}}` in the text itself. In a version that declares placeholders, the rules are checked on the cleaned HTML when the draft is saved and again when it is published, and a break is refused with `422 placeholder_malformed`; `details` has `reason`, `language` and, when there is one, `name`:

| Reason | Example |
|---|---|
| `undeclared` | `{{total}}` without a `total` in the declaration |
| `bad_name` | `{{ price }}`, `{{Price}}` |
| `unclosed`, `unopened` | `{{price` or `price}}` |
| `split` | `{{pro<b>duct</b>}}`: formatting inside a placeholder |
| `in_attribute` | a placeholder in a link's address |
| `in_title` | a placeholder in the title |
| `too_many` | more than 200 placeholders in one language's text, repeats included |

In such a version there is no way to write a literal `{{` or `}}`. A version without a declaration is never filled in, so its texts are not checked: braces there are plain text, as before.

When the draft is published, every language must use every declared placeholder, be English or Turkish, and have a label for every enum option. Otherwise publishing is refused with `422 placeholder_language_mismatch` (`reason` is `missing`, `unsupported_language` or `missing_label`; `missing` lists the names a language lacks).

Machine translation keeps placeholders: each one is sent as a marker the provider leaves alone and put back in the answer. A provider that still breaks one is caught by the check above.

### In the API

`GET /v1/documents/{key}`, `GET /v1/client/documents/{key}` and the documents of a gate check carry `placeholders` for a version that has them. `body_html` is then the template with its `{{name}}` placeholders, not a text to show to a customer. The fingerprint is that of the template.

To show such a version, render it (`POST /v1/documents/{key}/render`, or `POST /v1/client/documents/{key}/render` with a client token) and show the `html` of the answer. Record the decision with `render_id`; without it the answer is `400 render_required`. Imported decisions cannot be about a version with placeholders.

### In the panel

- **Variables in the text.** The editor's toolbar has **Insert variable**: it lists the draft's variables and puts the chosen one at the cursor as a chip, or opens the form for a new one and inserts it once it is declared. A chip is one piece: formatting covers it whole and Backspace removes it whole. It is saved as plain `{{name}}` text, the form checked above. Typing or pasting `{{name}}` turns it into a chip as well. A chip shows the variable's label in the text's language when it has one. Once the draft declares a variable, a chip whose name is not declared is outlined in red; before that, chips are plain.
- **The declaration.** The **Variables** card beside the draft opens a side panel with the draft's variables: name, type, required, personal data, the type's rules (longest text, currencies, how a date is written, the options of a choice with a label in Turkish and English), a label per language of the workspace and an example value. The panel checks the cheap rules before it sends anything; **Apply** saves the declaration with the draft. When the server refuses the save, the reason is shown at the variable and field it is about (from `details.field`, `name`, `reason` and `language`), and a refused text shows the reason above the editor. A variable the text uses cannot be renamed or removed until it is taken out of the text. A published version's variables are shown read-only.
- **Preview.** The **Customer view** of a version with variables is filled in with the example values by the server's renderer, the same code as a real render, through a panel-only request that writes nothing: `POST /api/panel/workspaces/{ws}/placeholder-preview` (session cookie only, not part of the management API, at most 120 a minute per person). A legend lists each example exactly as the renderer wrote it into the text (the request answers with `values`, each value formatted and unescaped), and personal data is marked as a sample. A required variable without an example is named instead of a preview.
- **Reading a published version.** The panel's version view and the [public page](#public-links) show each variable as a label such as `[Price]` (its label in the page's language, or else its name, `[price]`), never the braces and never a value. The public page adds a note that the bracketed parts are filled in for each customer.
:::

### Where the values come from

A document's `values_from_server_only` setting decides whether a client token may render it. When it is on, the values come only from a render your server makes with a server key for the customer (`customer` in the render request); a client token's render request is refused with `403 values_server_only`, and so is a decision with a render that was made otherwise. The decision itself may still be recorded through the client route: the server fixed the values, so the reader cannot change them.

A document's evidence retention says how long the evidence of a decision on it (the filled-in text and its values) is kept after the customer is erased: `none`, or a number of years with a basis, which is required. The default is 10 years with the basis "Evidence of the decision"; only admins change it, and a change applies to decisions recorded afterwards. See [Evidence retention](./privacy.md#evidence-retention).

It is on by default for the `contract` category and off for the others, and follows the category until it is set. Changing it needs the publisher role or the `documents:publish` scope, and is written to the audit log (`document.values_source_changed`). Saving the value already in effect changes nothing.

## The fingerprint

When a version is published, each language's text gets a SHA-256 fingerprint of its exact bytes. A gate check returns that fingerprint with the text. A decision must send it back, so the evidence states precisely which bytes the customer saw, and anyone can re-check it later from an export.

## Archiving

A document that is no longer used can be archived. It must first be removed from every gate, so a gate can't silently stop asking for it. Archived documents keep their versions and evidence, and can be restored.

## Public links

A document can have a public page that anyone can open without signing in: for a link in a footer, an app store listing, an e-mail or a printed receipt. It is off by default.

- **Turning it on.** On the document's page in the panel, switch on **Public link**. The panel shows the address with a copy button: `https://<your server>/doc/<workspace>/<document>`, for example `/doc/shop/terms`. The first part is the workspace's slug. The second is the document's own slug, made from its key the first time the link is turned on.
- **What the page shows.** The version in effect, with the workspace's name as the publisher, the version number and its effective date, a switch between the languages that version has, and the history of versions that have taken effect. Each history entry has its own address (`?v=2`), which keeps showing that version after newer ones take effect. Scheduled versions are never shown. The page has no scripts, works in dark mode and on a phone, and prints as a clean black-on-white copy with the address and version at the top.
- **Changing the address.** The document's slug can be edited under the link: 1 to 40 lowercase letters, digits and dashes, unique in the workspace. The old address stops working at once, with no redirect, so the panel asks before saving.
- **Turning it off.** The page disappears at once. The slug is kept, so turning the link on again brings back the same address. Turn it off when a page should no longer be read.
- **Not found looks the same.** A wrong address, a link that was turned off or whose slug changed, an archived document and a document with nothing in effect all show the same "not found" page. The page does not say which documents exist.
- **Not for search engines.** The pages tell search engines not to index them.

Only publishers and admins can turn a link on or off or change its slug, and each is written to the audit log (`document.public_link_enabled`, `document.public_link_disabled`, `document.public_slug_changed`). The workspace slug cannot be changed, and no workspace can be called `assets`: that path holds the pages' stylesheet and fonts. Every document the API returns has `public_url`, the address, or `null` while the link is off.

The address is built from [`OC_PUBLIC_URL`](../reference/configuration.md) only (or from `OC_PUBLIC_DOCS_URL`, when the pages have [their own host](../self-hosting/production.md#a-separate-host-for-legal-pages)), so set it to the address your customers reach the server at. Without it the link can still be turned on and the page is served at `/doc/…` on any address the server answers, but the panel shows no link and `public_url` is `null` in API responses: the address an app or an operator happened to use, often an internal one, is never handed to customers. Caches may keep a page for up to five minutes, and a page pinned to a version (`?v=`) for up to a day, even after the link is turned off.

## In the API

- `GET /v1/documents`: the documents in effect, without text (for a footer or a "legal" page).
- `GET /v1/documents/{key}?language=tr`: the version in effect, with text.
- `GET /v1/documents/{key}/versions/{n}`: any published version, for example to show a customer what they accepted back then.
- `GET /v1/client/documents/{key}`: for a client token, the text and version history to show in the app's own reader.
