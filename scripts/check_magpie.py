"""Local ZIP smoke test with the real Magpie CLI and Web host. No external accounts."""
import argparse, json, os, secrets, shutil, socket, subprocess, tempfile, time, zipfile
from pathlib import Path
from urllib.parse import urljoin
import requests
import win32job
import verify_release as release

LOOP = '127.0.0.1'

def unused():
    with socket.socket() as s:
        s.bind((LOOP,0))
        return s.getsockname()[1]

def listening(port):
    with socket.socket() as s:
        s.settimeout(.15)
        return s.connect_ex((LOOP,port))==0

def wait(fn, label, seconds=20):
    end=time.monotonic()+seconds
    while time.monotonic()<end:
        try:
            value=fn()
            if value: return value
        except (requests.ConnectionError, FileNotFoundError, json.JSONDecodeError):
            pass
        time.sleep(.2)
    raise RuntimeError('timeout: '+label)

def run(out, d, media):
    for name in (release.COMPANION,release.STANDALONE):
        with zipfile.ZipFile(out/name) as z:
            z.extractall(d)
    pkg=d/release.NAME
    home=d/'profile'
    orb=home/'Orbit'
    orb.mkdir(parents=True)
    for folder in ('.claude','.codex','.zcode/cli','.minimax','.dsh'):
        (home/folder).mkdir(parents=True)
    (orb/'hud.json').write_text('{"hidden":true,"mode":"glass"}')
    env={k:v for k,v in os.environ.items() if k.upper() in (
        'PATH','PATHEXT','SYSTEMROOT','WINDIR','SYSTEMDRIVE','COMSPEC','PROCESSOR_ARCHITECTURE',
        'PROGRAMFILES','PROGRAMFILES(X86)','PROGRAMW6432','NUMBER_OF_PROCESSORS')}
    for name in ('HOME','USERPROFILE','APPDATA','LOCALAPPDATA','XDG_CONFIG_HOME','WEBVIEW2_USER_DATA_FOLDER','TEMP','TMP'):
        p=home if name in ('HOME','USERPROFILE') else home/name
        p.mkdir(exist_ok=True)
        env[name]=str(p)
    gateway,web,service=unused(),unused(),unused()
    assert len({gateway,web,service})==3
    key=secrets.token_hex(32)
    env.update(ORBIT_DATA_DIR=str(orb),ORBIT_NO_TRAY='1',ORBIT_NO_BROWSER='1',
               MAGPIE_NO_ACCOUNTS='1',MAGPIE_PLUGIN_CATALOG='off',MAGPIE_BUN=shutil.which('bun'),
               MAGPIE_ADDR=f'{LOOP}:{gateway}',MAGPIE_WEB_KEY=key)
    cli=Path(shutil.which('magpie'))
    env['COMSPEC']=os.environ['COMSPEC']
    def call(*args):
        result=subprocess.run([cli,*args],cwd=pkg,env=env,capture_output=True,timeout=45)
        if result.returncode:
            raise RuntimeError('CLI error: '+' '.join(args[:2]))
        return result.stdout
    assert str(home).encode() in call('data')
    call('plugin','add','--yes',str(pkg))
    call('plugin','options',str(pkg),json.dumps({'port':service}))
    print('PASS isolated profile and ZIP install')
    session=requests.Session()
    session.trust_env=False
    base=f'http://{LOOP}:{web}'
    def descriptor():
        return json.loads((orb/'daemon.json').read_bytes())
    def live():
        entry=descriptor()
        url=f"http://{LOOP}:{entry['port']}/api/"
        if not listening(entry['port']): return None
        r=session.get(url+'health',timeout=3,allow_redirects=False)
        if r.ok and r.json().get('pid')==entry['pid']:
            return entry,url
    def api(path, body=None):
        r=session.request('GET' if body is None else 'POST',base+'/api/plugin-pages'+path,json=body,
                          headers={'Authorization':'Bearer '+key,'Origin':base,'X-Requested-With':'XMLHttpRequest'},
                          timeout=20,allow_redirects=False)
        assert r.status_code==200,('pages',path,r.status_code)
        return r.json()
    ports={gateway,web,service}
    previous=None
    owner=None
    job=win32job.CreateJobObject(None,'OrbitCheck'+secrets.token_hex(12))
    limits=win32job.QueryInformationJobObject(job,9)
    limits['BasicLimitInformation']['LimitFlags'] |= 0x2000
    win32job.SetInformationJobObject(job,9,limits)
    try:
        for phase in ('install','restart','independent','off','on'):
            if phase=='independent':
                # Exercise the optional installer's real confirmation and first launch.
                result=subprocess.run([env['COMSPEC'],'/d','/c','Install-Orbit.cmd'],input=b'Y\r\n\r\n',
                                      cwd=d,env=env,capture_output=True,timeout=50,creationflags=subprocess.CREATE_NO_WINDOW)
                if result.returncode:
                    raise RuntimeError('local installer failed: '+result.stderr.decode(errors='replace')[:240])
                owner=wait(live,'standalone start')[0]['pid']
                call('plugin','options',str(pkg),json.dumps({'port':service}))
                print('PASS confirmed installer')
            if phase in ('off','on'):
                call('plugin',phase,str(pkg))
            p=subprocess.Popen([cli.with_suffix('.exe'),'web','--no-open','--gateway','--addr',f'{LOOP}:{web}'],
                               cwd=home,env=env,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,
                               creationflags=subprocess.CREATE_NO_WINDOW)
            try:
                win32job.AssignProcessToJobObject(job,int(p._handle))
                wait(lambda:session.post(base+'/_magpie/sign-in',data={'key':key,'back':'/'},timeout=4,allow_redirects=False).status_code in (200,302,303),'login')
                pages=api('')
                if isinstance(pages,dict): pages=pages['pages']
                entries=[e for e in pages if e['title']=='Orbit']
                if phase=='off':
                    assert not entries and live()[0]['pid']==owner
                    print('PASS disabled, independent daemon still running')
                    continue
                e,=entries
                assert e['service'] and e['reads']==['usage:summary']
                launch=base+e['url']
                url=urljoin(launch,e['service']).rstrip('/')+'/'
                assert url.startswith(base+'/')
                assert 'orbitLauncher' in session.get(launch,timeout=25).text
                def ready():
                    cfg=json.loads((pkg/'launch/runtime.js').read_text().split('=',1)[1])
                    ports.add(cfg['port'])
                    r=session.get(url+'ready',headers={'Origin':'null'},timeout=4)
                    if r.ok and r.json()['instance']==cfg['instance']: return cfg
                cfg=wait(ready,'ready proxy')
                assert cfg['port']==service,'plugin options not applied'
                info,_=wait(live,'daemon')
                ports.add(info['port'])
                if phase in ('install','restart'):
                    owner=info['pid']
                assert info['pid']==owner
                def control(ticket,action='state',value=None):
                    return session.post(url+'control',headers={'Origin':'null','X-Orbit-Page':ticket},
                                        json={'action':action,'value':value},timeout=8,allow_redirects=False)
                if previous: assert previous!=cfg['ticket'] and control(previous).status_code==403
                previous=cfg['ticket']
                resp=control(previous)
                assert resp.ok and resp.json()['online'] and info['token'] not in resp.text
                if phase in ('independent','on'):
                    assert not resp.json()['hostStarted']
                if phase=='restart': assert resp.json()['desktop']['dock']['mode']=='float'
                for period in ('today','7d','30d'):
                    data=api('/read',{'spec':e['spec'],'read':'usage:summary','params':{'period':period}})
                    assert data['period']==period and data['calls']==0
                assert control(previous,'apply',{'hidden':True,'mode':'float'}).json()['desktop']['dock']['mode']=='float'
                assert (orb/'hud.json').is_file()
                print('PASS',phase,'proxy, ticket, three periods, HUD, shared daemon')
                if media and phase=='on':
                    subprocess.run(['node',Path(__file__).with_name('check_magpie_ui.cjs'),media],
                        input=json.dumps(dict(base=base,key=key)).encode(),check=True,timeout=85)
                    assert json.loads((orb/'usage-history.json').read_bytes())==dict(enabled=False,days=[])
                    saved=json.loads((orb/'hud.json').read_bytes())
                    assert saved['hiddenAgents']=='deepseek' and 'deepseek,minimax-code' in saved['agentOrder']
                    assert json.loads((orb/'magpie.json').read_bytes())['glance'] is False
                    assert saved['quietIdle'] and saved['firstAgent']=='codex' and saved['mode']=='edge'
                    subprocess.run(['ffmpeg','-v','error','-n','-f','concat','-safe','1','-i','frames.txt','-an',
                                    '-vf','pad=ceil(iw/2)*2:ceil(ih/2)*2,fps=15','-c:v','libx264','-pix_fmt','yuv420p',
                                    '-movflags','+faststart','magpie.mp4'],cwd=media,check=True,timeout=50)
            finally:
                if p.poll() is None: p.terminate()
                p.wait(timeout=10)
                wait(lambda:not any(listening(n) for n in (web,gateway,service)),'host ports',12)
                if phase in ('install','restart'):
                    print('host exit, daemon still live:', bool(live()) if (orb/'daemon.json').exists() else False)
    finally:
        try:
            if (orb/'daemon.json').exists():
                current=live()
                if current:
                    info,url=current
                    ports.add(info['port'])
                    session.post(url+'shutdown',headers={'X-Orbit-Token':info['token']},timeout=4,allow_redirects=False)
                    wait(lambda:not (orb/'daemon.json').exists(),'shutdown')
        finally:
            session.close()
            job.Close()
            wait(lambda:not any(listening(n) for n in ports),'release ports')
            print('PASS test listeners closed')

if __name__=='__main__':
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('out',type=Path)
    parser.add_argument('--media',type=Path)
    args=parser.parse_args()
    release.verify(args.out)
    with tempfile.TemporaryDirectory(dir=release.ROOT/'.orbit-build-c',prefix='mg-') as temp:
        run(args.out,Path(temp),args.media)
