"""Each server's own full command (picture and sound, written nowhere), 30 s of each 4K film on the Nvidia card:
alone (5 runs each, alternated, the first pair left out), then n together from 2 up, until one fails or the slowest
falls under real time. Ours: the ARGS lines of banc.test (BANC_ARGS=1); Jellyfin's: its own FFmpeg logs.
python3 duel_commandes.py <pf-args.txt> <jellyfin log dir> <ours ffmpeg dir> <jellyfin-ffmpeg dir> > out.jsonl"""
import glob, json, os, resource, shlex, statistics, subprocess, sys, threading, time

ARGS, LOGS, PF, JF = sys.argv[1:]
FILMS = ('heart-4k-sdr', 'interstellar-4k-hdr10', 'forrest-4k-hdr10', 'odyssee-4k-hdr10-imax', 'odyssee-4k-dv8-imax')


def film(a):
    return os.path.basename(a[a.index('-i') + 1].removeprefix('file:'))[:-4]


def short(a):
    i = a.index('-i')
    return a[:i + 1] + [a[i + 1].removeprefix('file:'), '-t', '30'] + a[i + 2:]


cmds = {}
for l in open(ARGS):
    if l.startswith('ARGS '):
        a = l[5:].split()
        cmds['ProtoFlix', film(a)] = [PF + '/bin/ffmpeg'] + short(a)
for f in sorted(glob.glob(LOGS + '/FFmpeg.Transcode-*.log')):
    for l in open(f, errors='replace'):
        if '/ffmpeg ' in l and ' -i ' in l:
            a = shlex.split(l)[1:]
            if '-ss' not in a:  # the film's start, not a jump
                cmds['Jellyfin', film(a)] = [JF + '/ffmpeg', '-nostdin', '-v', 'error'] + short(a[:a.index('-copyts')]) + ['-f', 'null', '-']
            break
LIB = {'ProtoFlix': PF + '/lib', 'Jellyfin': JF + '/lib'}


class Card:
    def __enter__(self):
        self.v = []
        self.p = subprocess.Popen(['nvidia-smi', '--query-gpu=memory.used,temperature.gpu,power.draw', '--format=csv,noheader,nounits', '-lms', '50'], stdout=subprocess.PIPE, text=True)
        self.t = threading.Thread(target=self.read, daemon=True); self.t.start()
        while not self.v:  # the tool itself can take a second to wake the card
            time.sleep(0.05)
        time.sleep(0.3)
        self.rest = self.v[-1][0]
        return self

    def read(self):
        for l in self.p.stdout:
            try:
                self.v.append([float(x) for x in l.split(',')])
            except ValueError:
                pass

    def __exit__(self, *a):
        self.p.terminate(); self.t.join()
        self.mo = round(max(x[0] for x in self.v) - self.rest); self.c = round(max(x[1] for x in self.v))


def tctl():
    for h in glob.glob('/sys/class/hwmon/hwmon*'):
        if open(h + '/name').read().strip() == 'k10temp':
            return int(open(h + '/temp1_input').read()) / 1000


def run(srv, f, n):
    for _ in range(40):
        if tctl() < 55:
            break
        time.sleep(3)
    time.sleep(3)
    env = dict(os.environ, LD_LIBRARY_PATH=LIB[srv])
    with Card() as c:
        t = time.time(); ps = [subprocess.Popen(cmds[srv, f], env=env, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE) for _ in range(n)]
        errs = [None] * n; mem = cpu = 0

        def wait(i, p):
            e = p.stderr.read(); _, st, ru = os.wait4(p.pid, 0); p.returncode = os.waitstatus_to_exitcode(st)
            errs[i] = (p.returncode, e.decode(errors='replace')[:160], ru.ru_utime + ru.ru_stime, ru.ru_maxrss // 1024, time.time() - t)
        ts = [threading.Thread(target=wait, args=x) for x in enumerate(ps)]
        for x in ts: x.start()
        for x in ts: x.join()
    bad = [e for e in errs if e[0]]
    return dict(duree_s=round(max(e[4] for e in errs), 2), processeur_s=round(sum(e[2] for e in errs), 2), memoire_mo=max(e[3] for e in errs), carte_mo=c.mo, carte_c=c.c, echecs=len(bad), erreur=bad[0][1] if bad else '')


def out(**k):
    print(json.dumps(k, ensure_ascii=False), flush=True)


for k, a in sorted(cmds.items()):
    out(commande=' '.join(a), serveur=k[0], film=k[1])
for f in FILMS:
    r = {'ProtoFlix': [], 'Jellyfin': []}
    for i in range(5):
        for s in (('ProtoFlix', 'Jellyfin') if i % 2 else ('Jellyfin', 'ProtoFlix')):
            r[s].append(run(s, f, 1))
    for s, v in r.items():
        v = v[1:]
        out(film=f, serveur=s, n=1, durees_s=[x['duree_s'] for x in v], **{k: round(statistics.median(x[k] for x in v), 2) for k in ('duree_s', 'processeur_s', 'memoire_mo', 'carte_mo')}, echecs=sum(x['echecs'] for x in v))
for f in FILMS:
    for s in ('ProtoFlix', 'Jellyfin'):
        for n in range(2, 13):
            x = run(s, f, n)
            if x['echecs']:  # once more: a failure must not come from one bad moment
                x['essai_2'] = run(s, f, n)
            out(film=f, serveur=s, n=n, vitesse=round(30 / x['duree_s'], 2), **x)
            if (x['echecs'] and x['essai_2']['echecs']) or 30 / x['duree_s'] < 1:
                break
out(fin=True)
