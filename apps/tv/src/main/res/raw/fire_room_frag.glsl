#version 300 es
// The picture: the stones and the logs lit by the fire as it burns at this moment, the embers, the flames.
// Half precision is enough for colours, and twice as quick on a set's chip; not for places and time.
precision mediump float;
precision highp int;
in highp vec2 uv, fire, film;
flat in vec4 lamp;
flat in vec3 high;
uniform sampler2D uLight;   // light received from the foot of the flames, left, middle, right, and from the embers (square roots)
uniform sampler2D uHigh;    // from their height, left, middle, right, and from the string of small lamps
uniform sampler2D uStone;   // colour of the surfaces (square roots), and how much each glows by itself
uniform sampler2D uPolish;  // polish of the hearth stone; the small lamps themselves, with their halo
uniform sampler2D uFlame;   // the decoder's picture itself: the app declares it so
uniform sampler2D uGlow;
uniform highp float uTime;
uniform float uDim, uLamps;
out vec4 o;

highp float hash(highp vec2 p) { uvec2 q = uvec2(ivec2(floor(p)) + 32768); q *= uvec2(1597334673u, 3812015801u); uint n = (q.x ^ q.y) * 1597334673u; n ^= n >> 15u; n *= 2246822519u; return float(n >> 8u) / 16777216.0; }
highp float noise(highp vec2 p) { highp vec2 i = floor(p), f = p - i; f = f * f * (3.0 - 2.0 * f); return mix(mix(hash(i), hash(i + vec2(1, 0)), f.x), mix(hash(i + vec2(0, 1)), hash(i + vec2(1, 1)), f.x), f.y); }

void main() {
    vec4 l = texture(uLight, uv); l *= l * 16.0;
    vec4 s = texture(uStone, uv);
    vec4 h = texture(uHigh, uv); h *= h * 16.0;
    float flames = dot(l.xyz, lamp.xyz) + dot(h.xyz, high);
    vec3 c = s.rgb * s.rgb * (flames * vec3(1.0, 0.41, 0.125) * 2.3 + l.w * lamp.w * vec3(1.0, 0.24, 0.04) * 0.75);
    // Christmas: small lamps that glimmer, each in its own time.
    vec2 k = texture(uPolish, uv).rg;
    if (uLamps > 0.0) c += s.rgb * s.rgb * h.w * uLamps * vec3(1.0, 0.60, 0.27);
    if (uLamps > 0.0 && k.y > 0.004) c += k.y * k.y * uLamps * (0.72 + 0.28 * sin(uTime * 1.1 + 40.0 * noise(uv * vec2(19.0, 11.0)))) * vec3(3.4, 1.75, 0.62);
    // The hearth stone, worn smooth, holds a dim image of the fire.
    c += k.x * texture(uGlow, vec2(fire.x, clamp(-fire.y * 2.2, 0.0, 1.0))).rgb * 2.8 * smoothstep(0.0, 0.3, fire.x) * smoothstep(1.0, 0.7, fire.x);
    // Embers breathe, each at its own pace.
    float e = s.a;
    if (e > 0.004) {
        float slow = noise(uv * vec2(34.0, 22.0) + vec2(uTime * 0.10, -uTime * 0.13)), quick = noise(uv * vec2(150.0, 95.0) + vec2(-uTime * 0.35, uTime * 0.25)) * 0.6 + 0.6 * noise(uv * vec2(420.0, 260.0));
        e *= (0.12 + 0.72 * slow + 0.52 * quick) * lamp.w;
        c += vec3(2.7, 0.20 + 0.38 * e, 0.01 + 0.05 * e * e) * e * e * 1.5;
    }
    highp vec2 g = clamp(fire, vec2(0.0), vec2(1.0));
    if (g == fire) {
        vec3 f = texture(uFlame, film).rgb; f = max(f - 0.012, 0.0) * 1.012;   // what the film's compression leaves in the black
        // It dies away before the edge of its window.
        vec2 rim = smoothstep(vec2(0.0), vec2(0.03, 0.04), fire) * smoothstep(vec2(0.0), vec2(0.03, 0.05), 1.0 - fire);
        c += f * f * 4.0 * 1.05 * rim.x * rim.y;
    }
    // The halo in the air and in the eye.
    c += texture(uGlow, g).rgb * 0.22 * exp(-length((fire - g) * vec2(1.5, 1.0)) * 5.0);
    c *= uDim;
    c = c * (2.51 * c + 0.03) / (c * (2.43 * c + 0.59) + 0.14);
    c = pow(clamp(c, 0.0, 1.0), vec3(1.0 / 2.2));
    // Eight bits show steps in the dark: a grain finer than a step hides them.
    c += (hash(gl_FragCoord.xy + floor(uTime * 24.0) * 7.0) - 0.5) / 255.0;
    o = vec4(c, 1.0);
}
