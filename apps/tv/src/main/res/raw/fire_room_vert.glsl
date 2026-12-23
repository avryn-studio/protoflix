#version 300 es
// The scene, and the light of the moment: what the foot of the fire and its height give now, left, middle, right.
uniform highp sampler2D uGlow;
uniform highp vec4 uView;     // the part of the picture shown (it drifts a little, for the panel): offset, scale
uniform highp vec4 uFrame;    // where the flames are in the picture: offset, scale
uniform highp float uEmbers;
uniform highp vec4 uTurn;     // where the picture is in what the decoder gives: offset, scale
out highp vec2 uv, fire, film;
flat out highp vec4 lamp;
flat out highp vec3 high;
highp float part(highp float a, highp float b, highp float low) {
    highp float s = 0.0;
    for (int y = 0; y < 3; y++) for (int x = 0; x < 4; x++) s += textureLod(uGlow, vec2(mix(a, b, (float(x) + 0.5) / 4.0), low + 0.15 * float(y)), 0.0).r;
    return s * 4.0 / 24.0;
}
// The play of light: further from its mean, darker in the lulls, and no brighter as a whole.
highp vec3 play(highp vec3 v, highp vec3 mean) { return v * 0.94 * sqrt(clamp(v / mean, 0.25, 1.9)); }
void main() {
    vec2 p = vec2(float((gl_VertexID << 1) & 2), float(gl_VertexID & 2));
    uv = uView.xy + p * uView.zw;
    fire = (uv - uFrame.xy) / uFrame.zw;
    film = uTurn.xy + fire * uTurn.zw;
    lamp = vec4(play(vec3(part(0.10, 0.42, 0.10), part(0.34, 0.66, 0.10), part(0.58, 0.90, 0.10)), vec3(0.035, 0.068, 0.068)), uEmbers);
    high = play(vec3(part(0.10, 0.42, 0.55), part(0.34, 0.66, 0.55), part(0.58, 0.90, 0.55)), vec3(0.029, 0.051, 0.023));
    gl_Position = vec4(p * 2.0 - 1.0, 0.0, 1.0);
}
