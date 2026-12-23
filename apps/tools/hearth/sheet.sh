#!/bin/sh
# One picture of the frames just filmed:   sh sheet.sh [columns]x[rows] [width of each]
cd "$(dirname "$0")/out" && ffmpeg -v error -y -i f%04d.jpg -vf "scale=${2:-640}:-1,tile=${1:-3x2}" -frames:v 1 -q:v 3 sheet.jpg
