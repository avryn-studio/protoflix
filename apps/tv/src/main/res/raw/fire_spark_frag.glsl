#version 300 es
precision mediump float;
in highp vec2 at;
in highp float heat;
uniform highp float uDim;
out vec4 o;
void main() {
    float d = max(0.0, 1.0 - dot(at, at));
    o = vec4(mix(vec3(0.95, 0.20, 0.03), vec3(1.0, 0.72, 0.34), heat) * d * d * heat * 1.25 * uDim, 1.0);
}
