# Design Foundations (From Scratch)

## Spatial rhythm and hierarchy

- **Proximity rule:** internal container padding must not exceed the gap between sibling containers; keep related items tight and separate distinct groups generously.
- **Heading spacing:** leave more space above a heading than below it so it binds to its own section.
- **4/8px scale:** stick to a predictable rhythm (`4, 8, 12, 16, 24, 32, 48px`) across padding, gaps, and section breaks.
- **One focal point:** spend boldness in one place per screen or section; keep surrounding chrome quiet and disciplined.

## Typography

- **Body & measure:** keep body copy at `14-16px` (never `< 12px` for body) and long-form paragraphs within `45-75ch` (no edge-to-edge text walls).
- **Scale & weight:** use clear step jumps between display, heading, body, and caption; balance multi-line headings visually.
- **Data & punctuation:** use `tabular-nums` for table numbers, KPIs, and comparisons; use `…` instead of `...`, curly quotes, and non-breaking spaces in units/shortcuts (`10 MB`, `⌘ K`).

## Color, contrast, and dark mode

- **Tinted neutrals:** on colored surfaces, tint secondary text from that surface's hue or foreground — never muddy mid-gray.
- **Dark mode independently:** never assume light-mode contrast carries over. Express elevation with lighter surface steps rather than drop shadows, and verify modal scrim opacity against the real background.
- **Single-accent discipline:** reserve the primary accent for primary actions and active states; never rely on color alone without text, icon, or shape cues.

## Defaults to refuse (unless explicitly requested)

- **Card-in-card kits:** chopping every block into identical rounded cards with the same soft grey shadow (`rgba(0,0,0,.1)`). Nested cards are always wrong.
- **Eyebrow kickers & section numbers:** ALL-CAPS tracked labels above headings and decorative `01 / 02 / 03` numbers when sequence adds no meaning.
- **Decorative surface habits:** gradient text, decorative blur/glass, one-sided accent bars on rounded boxes, hard offset shadows outside neobrutalism, monospace used as a "technical" costume instead of code/data.
- **Fake icons & masks:** emoji or unicode symbols standing in for an icon library; crude geometric masks pretending to cut out organic photos.

## UX copywriting

- **User perspective:** name features by user intent ("Notifications", not "Webhook Config").
- **Active, specific verbs:** say "Save API Key" or "Publish", not "Submit" or "Continue"; match the outcome toast ("Published") to the button verb.
- **Errors & empty states:** state what failed and how to recover without apologizing; treat empty states as clear invitations to act; end loading labels with `…` (`"Saving…"`).
