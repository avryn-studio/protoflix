# ADR 0023 : client Android TV natif en Compose, sans bibliothèque de composants

- **Statut** : accepté
- **Date** : 2026-11-07

## Contexte

`PRODUCT.md` prévoit des applications natives pour la TV. Le client doit reprendre les codes du web, être très beau et rester fluide sur une TV modeste. La référence du propriétaire a un Mali-G31, 2 Go de RAM et un userland 32 bits.

## Décision

- **Kotlin et Jetpack Compose** (`foundation`, `ui`, `animation`), avec **Media3 ExoPlayer** pour la lecture, dans `android-tv/`.
- **Ni Material ni `tv-material`** : les composants sont les nôtres, sur les jetons du web.
- **Pas de bibliothèque de navigation ni d'injection.**
- **Profil serveur `androidtv@1`** : il décrit ce que le lecteur sait porter, Matroska compris, et l'application le restreint à ce que la TV déclare.

## Conséquences

- APK de 2,4 Mo, contre 44 Mo pour Jellyfin sur le même appareil.
- Compose ne suffit pas seul sur un petit GPU : voir les règles de dessin dans `docs/tv/design.md`. La composition préalable des scènes a fait passer l'image médiane de 117 à 21 ms.
- Chaque contrôle est à écrire et à tester, focus compris.
- Une application mobile future pourra reprendre `data/` et la logique de lecture, pas les écrans.

## Alternatives

- **Leanback et Views** : fluide, mais le rendu et le focus sont imposés, loin de l'identité du web.
- **`tv-material`** : accélère les premiers écrans, ajoute du poids et un style à défaire.
- **Application web dans une WebView** : réutilise le web, mais le web exclut explicitement la télécommande (`PRODUCT.md`), et ni le HDR ni le passage audio n'y sont fiables.
- **Flutter** : moteur de rendu propre, plus lourd au démarrage, et intégration vidéo HDR moins directe.
