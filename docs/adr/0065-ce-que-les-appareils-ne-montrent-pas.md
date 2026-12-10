# ADR 0065 — Ce que les appareils ne montrent pas : appris en lecture

- **Statut** : Proposé le 2026-12-10, sur la demande du propriétaire (« méthode 2 » : que le système apprenne seul, pour tout appareil).
- **Date** : 2026-12-10

## Contexte

Sur la TV de référence, le décodeur Realtek accepte le HEVC fait par la carte AMD (`hevc_vaapi`), en 8 comme en 10 bits, puis ne sort aucune image : le son joue seul sous le rideau (2026-12-10, engine/ffmpeg/README.md, « Banc complet »). Le même HEVC fait par la RTX passe. Le décodeur déclare ce profil, donc la déclaration des capacités ne peut pas l'écarter.

La surveillance « pas d'image » de l'application existait pour un fichier lu tel quel. Elle demandait alors l'image au serveur, mais seulement pour cette visite : à la suivante, il fallait de nouveau attendre 12 s.

Le propriétaire a écarté deux autres pistes :
- chercher le réglage que ce décodeur refuse ;
- faire décoder hors écran une image d'essai par chaîne au premier lancement.

## Décision

1. **L'application dit ce qu'elle n'a pas montré.**
   - Le déclencheur : 3 s de film en main pendant 4 s, sans image (au lieu de 12 s après le début).
   - Elle l'envoie au serveur comme `no_picture`, avec le nom de son décodeur (`error.decoder`). Cela vaut pour un fichier lu tel quel ou remuxé, comme pour une conversion.
   - Avec un réseau lent ou un serveur en retard, le tampon reste court : il n'y a donc pas de refus.
2. **Le serveur retient ce qui a été envoyé, par appareil** (table `device_refusals`, migration 00068) :
   - la chaîne qui a fait l'image, vide pour l'image du fichier ;
   - le codec, les bits, la HDR ;
   - le décodeur, la dernière fois, le nombre de fois.
3. **Il ne l'envoie plus à cet appareil.**
   - Une image de fichier refusée est convertie (raison `video_refused_by_device`).
   - Un codec refusé sur une chaîne n'y est plus fait pour cet appareil, quelle que soit sa profondeur. Le placement choisit alors une autre carte (la RTX, qui garde la HDR) ou un autre codec.
   - H.264 n'est jamais retiré : c'est ce vers quoi tout se replie.
4. **À la première fois, l'application rouvre la session sans rien changer à sa déclaration.** Le serveur, qui vient d'apprendre, choisit autrement. Si la même chose revient (un serveur plus ancien, qui n'apprend pas), elle retire ce codec de sa déclaration pour la visite.
5. **L'administrateur voit et efface** :
   - « Ce que les appareils ne montrent pas », dans la page du serveur ;
   - `GET /api/v1/admin/devices/refusals` et `DELETE /api/v1/admin/devices/{id}/refusals`.
   - Un appareil supprimé emporte ses refus.

## Conséquences

- La première fois, le rideau dure environ 4 s de plus que d'habitude. Ensuite, plus jamais pour cet appareil.
- Un refus est appris par appareil, pas par modèle de décodeur : deux TV du même modèle apprennent chacune le leur. C'est plus sûr (une mise à jour du micrologiciel peut changer le décodeur), au prix d'une première fois par appareil.
- Une fausse alerte (une image vraiment très lente à venir) ne coûte qu'une autre carte ou une conversion, que l'administrateur peut effacer.
