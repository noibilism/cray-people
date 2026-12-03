#!/usr/bin/env python3
"""CPU accounting sampler for load runs on a shared box.
  cpuacct.py start        (forks a sampler, writes /tmp/cpuacct.pid)
  cpuacct.py stop <reqs>  (stops it, prints the split and CPU ms per request)
Classes: api = the API binary (PERF_BIN_PATTERN, default cray_perf_bin); db = Postgres backends serving the perf database
(PERF_DB, default cray_perf); k6 = the load generator; other = every other process (other agents, browsers, builds).
CPU time is attributed per pid by sampling /proc every 0.5 s, so short-lived and recycled backends are counted."""
import os, sys, time, json, signal
PAT = os.environ.get('PERF_BIN_PATTERN', 'cray_perf_bin'); DB = os.environ.get('PERF_DB', 'cray_perf')
HZ = os.sysconf('SC_CLK_TCK'); PIDF = '/tmp/cpuacct.pid'; OUT = '/tmp/cpuacct.json'

def classify(pid):
    try:
        cmd = open(f'/proc/{pid}/cmdline', 'rb').read().replace(b'\0', b' ').decode(errors='ignore')
    except Exception:
        return None
    if PAT in cmd: return 'api'
    if cmd.startswith('postgres:') and f' {DB} ' in cmd + ' ': return 'db'
    if '/k6' in cmd.split(' ')[0] or cmd.startswith('k6 '): return 'k6'
    return 'other'

def run():
    last = {}; acc = {'api': 0, 'db': 0, 'k6': 0, 'other': 0}; cls = {}
    def tot():
        f = open('/proc/stat').readline().split()[1:]
        v = list(map(int, f)); busy = sum(v[:3]) + sum(v[5:8]); idle = v[3] + v[4]
        return busy, idle
    b0, i0 = tot(); t0 = time.time(); stop = [False]
    signal.signal(signal.SIGTERM, lambda *a: stop.__setitem__(0, True))
    while not stop[0]:
        for d in os.listdir('/proc'):
            if not d.isdigit(): continue
            try:
                s = open(f'/proc/{d}/stat').read(); r = s[s.rfind(')') + 2:].split(); t = int(r[11]) + int(r[12])
            except Exception: continue
            if d not in cls: cls[d] = classify(d) or 'other'
            if d in last: acc[cls[d]] += max(0, t - last[d])
            elif cls[d] != 'other': acc[cls[d]] += 0
            last[d] = t
        time.sleep(0.5)
    b1, i1 = tot()
    json.dump({'acc': {k: v / HZ for k, v in acc.items()}, 'busy': (b1 - b0) / HZ, 'idle': (i1 - i0) / HZ, 'wall': time.time() - t0}, open(OUT, 'w'))

if sys.argv[1] == 'start':
    pid = os.fork()
    if pid == 0:
        os.setsid(); run(); os._exit(0)
    open(PIDF, 'w').write(str(pid))
else:
    n = float(sys.argv[2]) if len(sys.argv) > 2 else 1
    pid = int(open(PIDF).read()); os.kill(pid, signal.SIGTERM)
    for _ in range(40):
        time.sleep(0.25)
        try: os.kill(pid, 0)
        except OSError: break
    d = json.load(open(OUT)); a = d['acc']; srv = a['api'] + a['db']; cores = (d['busy'] + d['idle']) / d['wall']
    print(f"cpu over {d['wall']:.0f}s on {cores:.1f} cores (machine busy {100*d['busy']/(d['busy']+d['idle']):.0f}%): api {a['api']:.1f}s, postgres {a['db']:.1f}s, k6 {a['k6']:.1f}s, other processes {a['other']:.1f}s")
    print(f"server-side cpu per request: api {1000*a['api']/n:.2f} ms + postgres {1000*a['db']/n:.2f} ms = {1000*srv/n:.2f} ms (about {n/srv if srv else 0:.0f} req/s per core of server CPU); other-process share of all busy CPU {100*a['other']/max(d['busy'],1e-9):.0f}%")
