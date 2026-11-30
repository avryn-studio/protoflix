#!/usr/bin/env python3
"""What a user does after installing, on a blank system: first account, library,
scan, playing a file that needs conversion. Runs inside the system under test."""
import json, os, re, secrets, subprocess, sys, time, urllib.error, urllib.request

PORT = sys.argv[1] if len(sys.argv) > 1 else '8097'
H = f'http://127.0.0.1:{PORT}'
B = H + '/api/v1'
MEDIA = '/srv/films'
fails = []


def check(name, ok, detail=''):
    print(('OK   ' if ok else 'ÉCHEC'), name, detail if detail != '' else '', flush=True)
    if not ok:
        fails.append(name)


hdr = {'Content-Type': 'application/json', 'Origin': H}


def call(method, path, body=None, ok_errors=False):
    req = urllib.request.Request(B + path, method=method, headers=hdr, data=None if body is None else json.dumps(body).encode())
    try:
        with urllib.request.urlopen(req, timeout=120) as r:
            raw = r.read()
        return json.loads(raw) if raw else None
    except urllib.error.HTTPError as e:
        raw = e.read()
        if ok_errors:
            return {'http': e.code, **(json.loads(raw) if raw[:1] == b'{' else {})}
        raise SystemExit(f'{method} {path}: {e.code} {raw[:400]}')


def raw(url):
    req = urllib.request.Request(url if url.startswith('http') else H + url, headers=hdr)
    with urllib.request.urlopen(req, timeout=60) as r:
        return r.status, r.headers.get('Content-Type', ''), r.read()


for _ in range(60):
    try:
        if raw(H + '/livez')[0] == 200:
            break
    except OSError:
        pass
    time.sleep(0.5)
else:
    subprocess.call('journalctl -u protoflix -n 30 --no-pager -o cat | cut -c1-240', shell=True)
    raise SystemExit('le serveur ne répond pas')
check('le service répond', True)
check('démarré par systemd', subprocess.run(['systemctl', 'is-active', 'protoflix'], capture_output=True, text=True).stdout.strip() == 'active')
check('activé au démarrage', subprocess.run(['systemctl', 'is-enabled', 'protoflix'], capture_output=True, text=True).stdout.strip() == 'enabled')
pid = subprocess.run(['systemctl', 'show', '-p', 'MainPID', '--value', 'protoflix'], capture_output=True, text=True).stdout.strip()
user = subprocess.run(['ps', '-o', 'user=', '-p', pid], capture_output=True, text=True).stdout.strip()
check('ne tourne pas en root', user not in ('', 'root'), user)

status, ctype, body = raw(H + '/')
check("l'interface web est servie", status == 200 and 'text/html' in ctype and b'<div' in body, ctype)
info = call('GET', '/server/info')
check('création du premier compte demandée', info.get('setup_required') is True)
print('     version', info.get('version'), info.get('commit'))

# Like an administrator: the code is in the logs of the service.
logs = subprocess.run(['journalctl', '-u', 'protoflix', '--no-pager', '-o', 'cat'], capture_output=True, text=True).stdout
codes = re.findall(r'"setup_code":"([^"]+)"', logs)
check('code de premier démarrage dans les journaux', bool(codes))

pw = secrets.token_urlsafe(18)
r = call('POST', '/setup', {'email': 'admin@protoflix.test', 'password': pw, 'display_name': 'Admin', 'setup_token': codes[-1],
                            'device': {'name': 'essai', 'client': 'paquet'}, 'session_mode': 'token'})
hdr.update({'Authorization': 'Bearer ' + r['token'], 'X-Device-Secret': r['device_secret']})
check('compte administrateur créé', bool(r.get('token')))

report = call('GET', '/admin/server')
enc = report.get('encoding', {})
print('     moteur', json.dumps(enc, ensure_ascii=False)[:300])
check('FFmpeg trouvé', 'ffmpeg' in json.dumps(report).lower())

os.makedirs(MEDIA, exist_ok=True)
# ProtoFlix's own, shipped in the package (ADR 0041): the system has none.
FF = '/usr/lib/protoflix/ffmpeg/bin/ffmpeg' if os.path.exists('/usr/lib/protoflix/ffmpeg/bin/ffmpeg') else '/usr/local/lib/protoflix/ffmpeg/bin/ffmpeg'
# No other FFmpeg on this system: what converts below is ProtoFlix's own.
check('aucun FFmpeg du système, seul celui de ProtoFlix', subprocess.run('command -v ffmpeg', shell=True).returncode != 0 and os.path.exists(FF), FF)


def clip(name, *args):
    p = f'{MEDIA}/{name}'
    subprocess.check_call([FF, '-v', 'error', '-y', *args, p])
    os.chmod(p, 0o644)
    t = time.time() - 900
    os.utime(p, (t, t))


# A size that needs a real conversion, and HDR on a server without special hardware.
clip('Essai Conversion (2001).mkv', '-f', 'lavfi', '-i', 'testsrc2=s=1280x720:r=24:d=70', '-f', 'lavfi', '-i', 'sine=440:d=70',
     '-c:v', 'libx265', '-preset', 'ultrafast', '-x265-params', 'log-level=error', '-c:a', 'ac3', '-b:a', '192k')
clip('Essai Couleurs (2002).mkv', '-f', 'lavfi', '-i', 'testsrc2=s=1280x720:r=24:d=40', '-f', 'lavfi', '-i', 'sine=330:d=40',
     '-c:v', 'libx265', '-preset', 'ultrafast', '-pix_fmt', 'yuv420p10le', '-x265-params', 'log-level=error:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc',
     '-color_primaries', 'bt2020', '-color_trc', 'smpte2084', '-colorspace', 'bt2020nc', '-c:a', 'ac3', '-b:a', '192k')
clip('Essai Direct (2003).mp4', '-f', 'lavfi', '-i', 'testsrc2=s=640x360:r=24:d=20', '-f', 'lavfi', '-i', 'sine=220:d=20',
     '-c:v', 'libx264', '-preset', 'ultrafast', '-pix_fmt', 'yuv420p', '-movflags', '+faststart', '-c:a', 'aac')
os.chmod(MEDIA, 0o755)

lib = call('POST', '/libraries', {'name': 'Films', 'kind': 'movies', 'paths': [MEDIA]})
lid = lib['id']
check('bibliothèque créée', bool(lid), lib['admin']['sources'][0].get('state'))
items = []
for _ in range(90):
    items = call('GET', f'/items?library_id={lid}&limit=50')['items']
    if len(items) == 3 and all(i.get('duration_ms') for i in items):
        break
    time.sleep(1)
check('fichiers scannés, analysés, identifiés', len(items) == 3, [i['title'] for i in items])
by = {i['title']: i for i in items}
CAPS = {'profile': 'web-chromium@1'}


def play(title, want_mode):
    s = call('POST', '/playback/sessions', {'item_id': by[title]['id'], 'capabilities': CAPS}, ok_errors=True)
    if 'id' not in s:
        check(f'lecture de {title}', False, str(s)[:200])
        return
    url = s['delivery']['url']
    if s['mode'] == 'direct_play':
        status, _, data = raw(url)
        check(f'lecture de {title}: {s["mode"]}', s['mode'] == want_mode and status == 200 and len(data) > 1000, len(data))
    else:
        text, seg = '', None
        for _ in range(240):
            text = raw(url)[2].decode()
            names = [l for l in text.splitlines() if l and not l.startswith('#')]
            if names:
                seg = names[0]
                break
            time.sleep(0.25)
        base = url.rsplit('/', 1)[0] + '/'
        data = raw(base + seg)[2] if seg else b''
        tr = next((t for t in s.get('plan', {}).get('tracks', []) if t.get('kind') == 'video'), {}) if isinstance(s.get('plan'), dict) else {}
        check(f'lecture de {title}: {s["mode"]}', s['mode'] == want_mode and len(data) > 1000, f'{[r["code"] for r in s["reasons"]]}, 1er segment {len(data)} octets')
        for _ in range(8):
            v = call('GET', f"/playback/sessions/{s['id']}")
            if v.get('conversion_speed'):
                print(f"     vitesse {v['conversion_speed']}×")
                break
            time.sleep(1)
    call('DELETE', f"/playback/sessions/{s['id']}", ok_errors=True)


play('Essai Direct', 'direct_play')
play('Essai Conversion', 'transcode')
play('Essai Couleurs', 'transcode')

# Seek bar images: a library option, here read through the whole chain.
call('PATCH', f'/libraries/{lid}', {'previews_enabled': True})
prev = None
for _ in range(90):
    d = call('GET', f"/items/{by['Essai Conversion']['id']}")
    prev = d['editions'][0]['versions'][0].get('previews')
    if prev:
        break
    time.sleep(1)
check('aperçus de la barre de lecture', bool(prev), prev and prev.get('frames'))
if prev:
    status, ctype, data = raw(prev['sheets'][0])
    check('planche servie', status == 200 and ctype == 'image/jpeg' and len(data) > 1000, len(data))

check('test de débit', len(raw('/api/v1/playback/bandwidth-test?bytes=1024')[2]) == 1024)

# The filesystem protections must not have stopped anything silently.
log = subprocess.run("journalctl -u protoflix --no-pager -o cat | grep -E '\"level\":\"(WARN|ERROR)\"' | grep -v 'shutdown incomplete' | cut -c1-220 | sort | uniq -c | sort -rn | head -8",
                     shell=True, capture_output=True, text=True).stdout
print('     avertissements :', log.strip() or 'aucun')
bad = subprocess.run("journalctl -u protoflix --no-pager -o cat | grep -cE 'SIGSYS|Bad system call|code=killed|permission denied'", shell=True, capture_output=True, text=True).stdout.strip()
check('pas de refus du système', bad == '0', bad)

# Restart: what was created is still there.
subprocess.check_call(['systemctl', 'restart', 'protoflix'])
for _ in range(60):
    try:
        if raw(H + '/livez')[0] == 200:
            break
    except OSError:
        pass
    time.sleep(0.5)
check('redémarrage sans perte', len(call('GET', f'/items?library_id={lid}&limit=50')['items']) == 3)

print('RÉSULTAT', 'ÉCHEC : ' + ', '.join(fails) if fails else 'tout est bon', flush=True)
sys.exit(1 if fails else 0)
