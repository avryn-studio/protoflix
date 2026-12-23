#version 300 es
// The flames, small and blurred along one way at a time: the halo round them, and how much light they give.
precision highp float;
in vec2 uv;
uniform sampler2D uFrom;   // the first time, the decoder's picture itself: the app declares it so
uniform vec4 uTurn;        // where the picture is in it: offset, scale; past its edge the decoder leaves any colour
uniform vec2 uStride;
uniform bool uFirst;
out vec4 o;   // a quarter of the light: the target holds 0 to 1
vec3 light(vec2 at) { vec3 c = texture(uFrom, uTurn.xy + clamp(at, 0.0, 1.0) * uTurn.zw).rgb; return uFirst ? c * c : c; }
void main() {
    vec3 s = light(uv) * 0.196;
    s += (light(uv + uStride * 1.41) + light(uv - uStride * 1.41)) * 0.297;
    s += (light(uv + uStride * 3.29) + light(uv - uStride * 3.29)) * 0.094;
    s += (light(uv + uStride * 5.18) + light(uv - uStride * 5.18)) * 0.011;
    o = vec4(s, 1.0);
}
