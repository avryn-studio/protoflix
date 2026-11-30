---
version: 1
slug: "java-dev-protoflix-tv-ui-screens-home-kt-2886458e"
primary_target: "apps/tv/src/main/java/dev/protoflix/tv/ui/screens/Home.kt"
related_targets: []
---

Scope: ProtoFlix Android TV app, viewer surfaces (home, title, browse, search, settings, player). Mode: Experience; settings are Operate.
Audience: household viewers on a sofa, three metres from a TV, with a remote. Job: resume or choose, and watch.
Constraints: web's visual world is fixed (DESIGN.md). Reference TV: Mali-G31, 2 GB RAM, 32-bit. Must stay fluid; effects can be turned off.

## Direction contract

THESIS: Each home row owns the whole screen, and up/down change floor in one press. Refuses the category default of a hero over endlessly scrolling rows.
OWN-WORLD: The web's dark room: #0a0a0b neutral ground, title-derived tone, Geist, Lucide stroke icons, gold 4K badge, red only in the logo; white 4+4 focus ring.
STORY: The viewer sees one film as if already on a cinema screen, knows the floor from the lift index, and presses OK to resume or open.
FIRST VIEWPORT: Full-bleed backdrop. Bottom-left at x=128: logo, meta, badges, two-line synopsis, action pill. Right edge: floor index with current floor centred at H2. Bottom: 300x169 strip of the floor's titles, selected carrying the page's one focus ring (amended after the finish review; the user is told). Icon rail at left.
FORM: "Les étages", third of the structures shown; user-picked from the dealt hand. seed:3f933ca8a161560e
FINISH: unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance
