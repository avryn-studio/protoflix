#version 300 es
precision highp float;
in vec2 at;
flat in float lit;
uniform sampler2D uText;
uniform float uDim;
out vec4 o;
void main() { o = vec4(vec3(0.94, 0.60, 0.33) * texture(uText, vec2(at.x, 1.0 - at.y)).a * lit * uDim, 1.0); }
