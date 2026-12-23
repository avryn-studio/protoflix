# Le feu de cheminée de la TV

De quoi refaire, sur un PC, les images et le film de l'écran de veille « Feu de cheminée » ([ADR 0043](../../../docs/adr/0043-economiseur-d-ecran-de-la-tv.md)). Rien ici n'est embarqué dans l'application. Il faut Chrome avec WebGPU, Python avec numpy et Pillow, et ffmpeg.

```sh
python serve.py &                                             # http://localhost:8765, écrit dans out/
sh shoot.sh 'bake.html?w=1920&auto=32&rest=2' 3600            # l'âtre et ses sept éclairages
sh shoot.sh 'bake.html?w=1920&auto=32&rest=2&noel' 3600       # le même, décoré pour Noël
sh shoot.sh 'gas.html?film=48&from=5&n=352&w=1072&rest=12' 2400  # les flammes, simulées en 3D
python loop.py                                                # le film en boucle, muet -> res/raw
sh pictures.sh                                                # l'âtre en WebP -> res/raw
NOEL=1 sh pictures.sh                                         # celui de Noël
sh shoot.sh 'fire.html?n=300&w=1280' 600                      # le tout, avec les shaders de la TV -> out/f*.jpg ; &noel pour Noël
```

Un seul `shoot.sh` à la fois : il ferme son propre Chrome en partant.
