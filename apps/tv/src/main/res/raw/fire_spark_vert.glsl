#version 300 es
// Sparks: each lives a few seconds, then another starts elsewhere. Its path comes from its number and the time alone.
uniform highp float uTime, uAspect;
uniform highp vec4 uView, uFrame;
out highp vec2 at;
out highp float heat;
highp float hash(highp float n) { highp uint u = uint(int(n) + 32768) * 1597334673u; u ^= u >> 15u; u *= 2246822519u; u ^= u >> 13u; return float(u >> 8u) / 16777216.0; }
highp vec2 path(highp float k, highp float life, highp float a) {
    highp float x = 0.5 + (hash(k) - 0.5) * 0.62, y = 0.14 + 0.20 * hash(k + 1.0);
    highp float up = (0.28 + 0.50 * hash(k + 2.0)) * a - 0.10 * a * a, w = 2.0 + 3.0 * hash(k + 3.0), turn = 6.283 * hash(k + 4.0);
    x += (hash(k + 5.0) - 0.5) * 0.22 * a + 0.030 * a * sin(a * w * 1.7 + turn) + 0.012 * sin(a * w * 4.3 + turn * 2.0);
    return vec2(x, y + up);
}
void main() {
    highp float n = float(gl_InstanceID), life = 1.1 + 1.9 * hash(n * 17.0 + 3.0), rest = life + 5.0 * hash(n * 17.0 + 5.0) + 1.0;
    highp float turn = uTime / rest + hash(n * 17.0 + 7.0), k = floor(turn) * 211.0 + n * 1009.0, a = fract(turn) * rest;
    highp vec2 p = path(k, life, a), q = path(k, life, max(a - 0.035, 0.0));
    heat = a > life ? 0.0 : pow(1.0 - a / life, 0.8) * smoothstep(0.0, 0.05, a) * (0.55 + 0.45 * hash(k + 6.0)) * (0.75 + 0.25 * sin(a * 31.0 + n)) * smoothstep(0.79, 0.62, p.y);   // gone up the flue before the arch
    at = vec2(float(gl_VertexID & 1), float(gl_VertexID >> 1)) * 2.0 - 1.0;
    p = uFrame.xy + p * uFrame.zw; q = uFrame.xy + q * uFrame.zw;
    highp vec2 dir = (p - q) * vec2(uAspect, 1.0); highp float len = length(dir); dir = len > 1e-5 ? dir / len : vec2(0, 1);
    highp float r = 0.0021 * (0.7 + 0.8 * hash(k + 8.0));
    highp vec2 c = (p + q) * 0.5 + (dir * at.y * (len * 0.5 + r) + vec2(dir.y, -dir.x) * at.x * r) / vec2(uAspect, 1.0);
    gl_Position = heat > 0.0 ? vec4(((c - uView.xy) / uView.zw) * 2.0 - 1.0, 0.0, 1.0) : vec4(2.0, 2.0, 0.0, 1.0);
}
