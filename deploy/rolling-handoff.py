"""Rolling handoff for the host-network, JSON Compose deployment behind nginx.

Run as root under systemd-run --wait --collect. Requires a preloaded image
with SUB2API_ROLLOUT_BRIDGE support and no incompatible database migrations.
The HTTP-only bridge has its own Compose project. Never stop a live instance
just because its drain budget expired. A failed primary stays behind the
working bridge until a human can restore it; backups are kept in the run dir.
"""
import argparse
import copy
import datetime
import fcntl
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time
import urllib.request


def cmd(*args, timeout=30):
    return subprocess.check_output(args, timeout=timeout, text=True).strip()


def log(*args):
    print(datetime.datetime.now().astimezone().isoformat(), *args, flush=True)


def slot_protected(cid):
    output = subprocess.check_output(['docker', 'logs', '--tail', '1200', cid], stderr=subprocess.STDOUT, timeout=15)
    return b'rolling handoff: preserving live concurrency slots' in output


def check(ok, msg):
    if not ok:
        raise RuntimeError(msg)


def replace(path, expected, data):
    check(path.resolve() == path and path.read_bytes() == expected, f'concurrent change: {path}')
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as f:
        f.write(data)
        os.fchmod(f.fileno(), path.stat().st_mode & 0o777)
        f.flush()
        os.fsync(f.fileno())
    tmp = Path(f.name)
    check(tmp.resolve() == tmp and tmp.parent == path.parent and path.read_bytes() == expected, 'unsafe replacement')
    os.replace(tmp, path)


def healthy(port):
    try:
        with urllib.request.urlopen(f'http://127.0.0.1:{port}/health', timeout=2) as r:
            return json.load(r).get('status') == 'ok'
    except (OSError, ValueError):
        return False


def ready(port):
    for _ in range(60):
        if healthy(port):
            return
        time.sleep(.5)
    raise RuntimeError(f'health failed on :{port}')


def drain(port, serving, seconds):
    deadline = time.monotonic() + seconds
    vacant = 0
    last = None
    while time.monotonic() < deadline:
        check(healthy(serving) or healthy(serving), f'unhealthy serving port {serving}')
        rows = cmd('ss', '-Htn', f'( sport = :{port} )')
        count = sum(1 for row in rows.splitlines() if row.split()[0] not in ('TIME-WAIT', 'FIN-WAIT-1', 'FIN-WAIT-2', 'LAST-ACK', 'CLOSING'))
        if count != last:
            log('draining', port, 'remaining', count)
            last = count
        vacant = 0 if count else vacant + 1
        if vacant >= 3:
            return
        time.sleep(2)
    raise TimeoutError(f'live requests on :{port}; refusing to stop')


def reload_nginx():
    cmd('nginx', '-t', '-q')
    cmd('systemctl', 'reload', 'nginx')


def run(args):
    os.umask(0o077)
    root = args.root.resolve(strict=True)
    lock = (root / '.rolling.lock').open('a')
    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    compose = root / 'compose.yml'
    before = compose.read_bytes()
    source = json.loads(before)
    app = source['services']['sub2api']
    check(app['image'] == args.previous and app['network_mode'] == 'host', 'unexpected source deployment')
    check(app['environment']['SERVER_HOST'] == '127.0.0.1' and str(app['environment']['SERVER_PORT']) == '8080', 'unexpected bind')
    check(str(app['environment']['SERVER_GRACEFUL_SHUTDOWN_TIMEOUT']) == '240', 'review stop grace before deploying')
    check(re.fullmatch(r'sub2api-local:[a-zA-Z0-9._-]+', args.image) and args.previous != args.image, 'unexpected image tag')
    check(cmd('docker','image','inspect',args.image,'--format','{{.Id}}') == args.digest, 'image digest mismatch')
    main = ['docker','compose','--project-directory',str(root),'-p','sub2api','-f',str(compose)]
    old_id = cmd(*main,'ps','-q','sub2api')
    check(cmd('docker','inspect',old_id,'--format','{{.Config.Image}} {{.State.Health.Status}}') == args.previous+' healthy', 'unhealthy primary')
    check(healthy(8080) and not cmd('ss','-Hltn','( sport = :18082 )'), 'check ports')
    cmd('nginx','-t','-q')
    routes = [Path(p).resolve(strict=True) for p in args.nginx]
    originals = {p:p.read_bytes() for p in routes}
    staged = {p:b.replace(b'proxy_pass http://127.0.0.1:8080;',b'proxy_pass http://127.0.0.1:18082;') for p,b in originals.items()}
    check(all(staged[p] != originals[p] for p in routes), 'missing nginx target')
    work = Path(tempfile.mkdtemp(prefix='rolling-', dir=root/'operations'))
    log('backup and rollback directory',work)
    (work/'compose.before.yml').write_bytes(before)
    for p in routes:
        (work/p.name).write_bytes(originals[p])
    app['image'] = args.image
    app['stop_grace_period'] = '270s'
    bridge = copy.deepcopy(app)
    bridge.pop('depends_on', None)
    bridge['environment'].update(SUB2API_ROLLOUT_BRIDGE='1',SERVER_PORT='18082',DATABASE_MAX_OPEN_CONNS='20',DATABASE_MAX_IDLE_CONNS='5')
    bridge['healthcheck']['test'][-1] = 'http://127.0.0.1:18082/health'
    bridge['user'] = '1000:1000'
    bridge['restart'] = 'no'
    temp = work/'bridge.yml'
    temp.write_text(json.dumps({'services':{'bridge':bridge}}))
    secondary = ['docker','compose','--project-directory',str(root),'-p','sub2api-rolling','-f',str(temp)]
    check(not cmd(*secondary,'ps','-a','-q'), 'previous handoff still present')
    cmd(*secondary,'config','--quiet')
    up = ['up','-d','--no-deps','--pull','never','--no-build']
    cmd(*secondary,*up,'bridge')
    bridge_id = cmd(*secondary,'ps','-q','bridge')
    switched = []
    primary_ok = True
    try:
        ready(18082)
        check(slot_protected(bridge_id), 'missing slot protection')
        check(healthy(8080), 'old backend failed before handoff')
        log('bridge ready',bridge_id[:12])
        for p in routes:
            replace(p, originals[p], staged[p])
            switched.append(p)
        reload_nginx()
        log('traffic switched to bridge')
        drain(8080, 18082, args.timeout)
        check(cmd(*main,'ps','-q','sub2api') == old_id, 'primary changed during handoff')
        check(cmd('docker','image','inspect',args.image,'--format','{{.Id}}') == args.digest, 'image changed')
        app['environment']['SUB2API_PRESERVE_SLOTS_UNTIL'] = str(int(time.time())+min(7100,args.timeout+600))
        after = json.dumps(source,indent=2,ensure_ascii=False).encode()+b'\n'
        (work/'compose.after.yml').write_bytes(after)
        cmd('docker','compose','--project-directory',str(root),'-p','sub2api','-f',str(work/'compose.after.yml'),'config','--quiet')
        replace(compose, before, after)
        primary_ok = False
        try:
            cmd(*main,*up,'sub2api',timeout=330)
            ready(8080)
            new_id = cmd(*main,'ps','-q','sub2api')
            check(new_id != old_id and slot_protected(new_id), 'new instance did not preserve slots')
            primary_ok = True
            log('new primary ready',new_id[:12])
        except Exception:
            replace(compose, after, before)
            log('primary failed, retaining bridge and previous config; do not clear active Redis slots')
            raise
    finally:
        if primary_ok:
            for p in switched:
                replace(p, staged[p], originals[p])
            if switched:
                reload_nginx()
                log('restored primary routes')
            drain(18082,8080,args.timeout)
            check(cmd(*secondary,'ps','-q','bridge') == bridge_id,'bridge changed')
            cmd(*secondary,'down',timeout=300)
            log('bridge retired')
    check(healthy(8080), 'post-check failed')
    log('handoff complete')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--root',type=Path,required=True)
    parser.add_argument('--previous',required=True)
    parser.add_argument('--image',required=True)
    parser.add_argument('--digest',required=True)
    parser.add_argument('--nginx',nargs='+',required=True)
    parser.add_argument('--timeout',type=int,default=1500)
    run(parser.parse_args())
