---
version: 1
slug: "tlin-dev-protoflix-mobile-screens-home-kt-5d415650"
primary_target: "apps/mobile/src/commonMain/kotlin/dev/protoflix/mobile/screens/Home.kt"
related_targets: ["apps/mobile/src/commonMain/kotlin/dev/protoflix/mobile/screens/Title.kt","apps/mobile/src/commonMain/kotlin/dev/protoflix/mobile/ui/Theme.kt"]
---

Scope: ProtoFlix phone app (apps/mobile, Compose; Android first), viewer surfaces: home, libraries, title page, search, music, offline, player, sign-in, account panel, module pages. Mode: Experience for home, title, player, music; the Serveur tab (administration) is Operate and gets precision, not spectacle.
Audience: household viewers on their phone, evening, low light, one hand; admins checking their server. Job: resume what they were watching, pick something new, play it.
Constraints: the web's dark room (DESIGN.md) stays: near-black ground, colour from the title, red only in the logo, Geist. Bottom tab bar kept (user). References the user chose: Netflix / Disney+ (immersion, dense rows) and Spotify / Arc (colour from the content, expressive motion). Rich motion, reduced when Android asks. Test library has no artwork: drawn scenes must carry the screens without images.

## Direction contract

THESIS: The room takes the colour of what you were watching: the top of home floods with the resumed title's colour, and resuming is a stack of cards you thumb through. Refuses the category's static hero over identical rows.
OWN-WORLD: #0a0a0b ground; a title-derived tone (sampled from its art, else its drawn scene) floods the top third and fades to black; Geist at display weight with tight tracking; white pill primary action; cards 22dp radius with soft offset shadows; red only in ProtoFlix.
STORY: The viewer sees at once what they were watching, in its colour, says yes with one touch, or swipes the stack to the next thing in progress, then browses rows below.
FIRST VIEWPORT: Top 60% is the tone field. Brand left (red play triangle, Proto white, Flix red), the account's initial avatar right. The title in display type (40sp) with its meta line under it (episode, time left); no greeting above it, as the craft floor bans an eyebrow over a heading. A stack of up to three resume cards: the front one 16:10 art (16:10 rather than 16:9 so the poster row still starts inside the first viewport on a 412dp phone), "Reprendre" with the time left and its progress, one round white play button; the cards behind show their art only. Throwing the front card aside brings the next forward and the field recolours; dots under the stack. Below: "Films ajoutés récemment" poster row starts above the tab bar.
FORM: "La salle qui prend la couleur", position 2 on the ranked list, chosen by the user from the dealt hand. seed:bb570b074a2f04cf
FINISH: unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance
