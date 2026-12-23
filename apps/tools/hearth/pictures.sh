#!/bin/sh
# The hearth traced by bake.html, as the TV carries it.   sh pictures.sh [quality] ; with NOEL=1 the one of ?noel
cd "$(dirname "$0")" && to=../../tv/src/main/res/raw
[ -n "$NOEL" ] && from=out/n_ name=noel || from=out/ name=fire
for p in left:left middle:middle right:right embers:embers lefthigh:left_high middlehigh:middle_high righthigh:right_high albedo:stone glow:shine polish:polish ${NOEL:+lamps:lamps bulbs:halo}; do
  look=null
  # The halo of the small lamps in the eye, drawn once and for all.
  [ "$p" = bulbs:halo ] && look="format=gray,split=3[a][b][c];[b]gblur=4.4,lut=y=val*0.9[d];[c]gblur=18,lut=y=val*1.6[e];[a][d]blend=all_mode=screen[f];[f][e]blend=all_mode=screen"
  ffmpeg -v error -y -i $from${p%:*}.png -filter_complex "$look" -c:v libwebp -quality "${1:-88}" $to/${name}_${p#*:}.webp || exit 1
done
ls -l $to/${name}_*.webp
