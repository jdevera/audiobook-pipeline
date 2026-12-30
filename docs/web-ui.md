# abp web interface

The Go templates in `internal/web/page.html` provide navigation, headings and page structure. The embedded `ui.js` provides shared controls and icons. `app.js` renders live data and handles decisions. The browser needs no external assets.

## Visual language

Use the variables in `style.css` for text, surfaces, borders, spacing and control sizes. Use ink for content, muted text for supporting details, blue for actions and selection, green for agreement and amber for differences. Keep book titles in the existing serif face and use the system sans-serif for controls and data.

Use `icon(name)` for a Lucide symbol and `comparisonResult(value)` for a labeled result. Each result includes text so it remains clear without color. Keep icon names fixed in code and escape external values with `text()`.

## Decisions

Give each review one primary action that states what happens next. Match uses a separate list of selectable actions with icons, titles and explanations. The confirmation button names the next step. Use `actionList(toolbar)` for secondary links on other screens.

Show differences before agreements. Use a labeled comparison table and put extra facts in a definition list. Keep the evidence visible while the user switches between options. For more than three editions, show the full list beside the comparison on desktop and above it on mobile. Let the page scroll as a whole.

Previewing a candidate changes the comparison locally. Keep the chapter count and first differing mark visible. Put the full list and extra metadata together in one optional section before the decision. Open the cover in a dialog with a close button and Escape. The confirmation button accepts the prepared proposal and starts chapter checks. Show the points earned out of 13, with 4 each for title and length, 2 each for author and narrator, and 1 for abridgement. Missing clues earn no points.
