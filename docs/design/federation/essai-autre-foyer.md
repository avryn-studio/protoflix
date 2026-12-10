# Essai des liens chez un autre foyer (recette)

But : relier pour de vrai deux maisons, au lieu d'une maison et d'un téléphone en 4G (ADR 0050 et 0052). C'est le point « Un vrai lien chez quelqu'un d'autre » du plan V2.

Rien n'est fait tant que le propriétaire n'a pas obtenu l'accord de la personne et un créneau. On ne touche à rien d'autre chez elle.

## Les deux côtés

- **Maison** : le serveur d'essai du portable de la maison (Ubuntu, Docker), qui est joignable depuis Internet en IPv6. Le pare-feu IPv6 de la box laisse entrer, ce qui est vérifié le 10 décembre depuis OVH. Le Pixel 6 peut servir aussi, mais il filtre l'IPv6 entrant.
- **Autre foyer** : la machine Linux de la personne, ici le N100 du collègue. On lance un **serveur d'essai à part**, sous le compte de banc et sans root, sur le port 8197, avec ses propres données. On ne touche pas à son ProtoFlix à lui (port 8097).
  - S'il préfère relier son vrai serveur, il faut une version à jour des liens v2 (1.2 ou plus) et son accord pour ce qu'il partage.

## Ce qu'on demande à la personne

1. Un créneau d'environ une heure, pendant lequel la machine peut envoyer quelques Go.
2. Facultatif : ouvrir un port TCP (8443) vers la machine, ou dire si son accès a l'IPv6. Sans ni l'un ni l'autre, l'essai passe par le rendez-vous, ce qu'on veut aussi essayer.
3. Rien d'autre : aucun compte, aucun mot de passe, aucune donnée de chez elle n'est lue.

## Déroulé

Version des deux serveurs : la même build de main, avec les liens v2. Médias : deux films et une série courte, faits avec `ffmpeg -f lavfi` (mire et son), jamais des fichiers de la maison.

1. **HTTPS direct.**
   - La maison démarre avec `PROTOFLIX_FEDERATION_TLS_ADDR=:8443` et invite.
   - Le code porte `https://[IPv6 de la maison]:8443`.
   - L'autre foyer accepte.
   - Attendu : `route.via = direct` et une adresse `https://`. La clé est épinglée sans autorité.
2. **Partage, lecture, copie** dans les deux sens :
   - lecture directe et lecture convertie relayées ;
   - copie d'un film et d'une saison, SHA-256 vérifié.
   - Mesurer le premier Mo, le premier segment et le débit de copie.
3. **Rendez-vous v2.**
   - Couper le port 8443 et la connexion inversée : redémarrer la maison sans TLS, avec un pare-feu sortant vers l'adresse de l'autre.
   - Allumer « Rendez-vous protoflix.club » des deux côtés.
   - Attendu : `route.via = punched`. Le jeton change à l'heure pleine sans couper le passage : rester au moins jusqu'à une heure pleine.
   - Noter si l'IPv6 sert, puis refaire sans IPv6.
4. **Invitation par le rendez-vous** : une nouvelle invitation, acceptée alors qu'aucune adresse du code ne répond.
5. **Défaire le lien.** Noter que les copies restent.
6. **Ranger** : arrêter le serveur d'essai, effacer ses données et le binaire dans le compte de banc, et dire à la personne que c'est fini.

Chaque mesure va dans [README.md](README.md) (section Essais), avec ses conditions : débits des deux accès, heure, versions.
