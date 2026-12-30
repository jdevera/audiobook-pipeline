# abp web interface

The Go templates in `internal/web/page.html` provide navigation, headings and page structure. The embedded `ui.js` provides shared controls and icons. `app.js` renders live data and handles decisions. The browser needs no external assets.

## Visual language

Use the variables in `style.css` for text, surfaces, borders, spacing and control sizes. Use ink for content, muted text for supporting details, blue for actions and selection, green for agreement and amber for differences. Keep book titles in the existing serif face and use the system sans-serif for controls and data.

Use `icon(name)` for a Lucide symbol and `comparisonResult(value)` for a labeled result. Each result includes text so it remains clear without color. Keep icon names fixed in code and escape external values with `text()`.

## Decisions

Give each review one primary action that states what happens next. Put common edits alongside it. Use `actionMenu(toolbar)` for occasional actions and keep the labels explicit. The menu closes on Escape or when focus moves outside it.

Show differences before agreements. Use a labeled comparison table and put extra facts in a definition list. Keep the evidence visible while the user switches between options. For more than three editions, use a scrolling list beside the comparison on desktop and above it on mobile.

Previewing a candidate changes the comparison locally. The primary button accepts the current proposal or asks the worker to rerun Match with another edition. The full chapter list has its own heading only when a list is available.
