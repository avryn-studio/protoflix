#version 300 es
// A few words on the dark stone, lit by the fire like the rest: brighter when it flares, never white.
uniform highp sampler2D uGlow;
uniform highp vec4 uBox;   // centre, size, in parts of the screen
out highp vec2 at;
flat out highp float lit;
void main() {
    at = vec2(float(gl_VertexID & 1), float(gl_VertexID >> 1));
    highp float s = 0.0;
    for (int i = 0; i < 12; i++) s += textureLod(uGlow, vec2(0.2 + 0.2 * float(i & 3), 0.15 + 0.3 * float(i >> 2)), 0.0).r;
    lit = 0.62 + 0.38 * clamp(s * 4.0 / 12.0 * 1.5, 0.0, 1.0);
    gl_Position = vec4((uBox.xy + (at - 0.5) * uBox.zw) * 2.0 - 1.0, 0.0, 1.0);
}
