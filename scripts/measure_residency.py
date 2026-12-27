"""Measure a build on a private Win32 desktop. Requires pywin32 and requests."""
import argparse, hashlib, json, os, socket, subprocess, tempfile, time, uuid
from pathlib import Path
import requests, win32service, win32process, win32event, win32api, win32job, win32gui


def check_drag(desktop, pid, post):
    """Deliver mouse messages only to the isolated HWND, without moving the system cursor."""
    handles = []
    def collect(hwnd, _):
        if win32process.GetWindowThreadProcessId(hwnd)[1] == pid and win32gui.GetClassName(hwnd)=='OrbitIslandWindow':
            handles.append(hwnd)
        return True
    for handle in desktop.EnumDesktopWindows(): collect(handle,None)
    hwnd, = handles
    monitors = [win32api.GetMonitorInfo(m) for m,_,_ in win32api.EnumDisplayMonitors()]
    if len(monitors)<2:
        print('SKIP dual-screen message test')
        return
    config = dict(mode='mini',through=False,hidden=False,hideFullscreen=False,scale=1,edge='top',offset=.5)
    post('hud',dict(config,monitor=monitors[0]['Device']))
    time.sleep(.4)
    for m in [monitors[1],monitors[0]]:
        x,y,r,b=m['Work']
        for edge, target in [('left',(x,(y+b)//2)),('bottom',((x+r)//2,b-1)),
                             ('right',(r-1,(y+b)//2)),('top',((x+r)//2,y))]:
            ox,oy,_,_=win32gui.GetWindowRect(hwnd)
            start={'top':(320,31),'left':(31,260),'bottom':(320,489),'right':(609,260)}[config['edge']]
            def send(msg,pt):
                lp=(pt[0]&65535)|((pt[1]&65535)<<16)
                win32gui.SendMessageTimeout(hwnd,msg,int(msg==513),lp,2,2500)
            send(513,start)
            send(514,(target[0]-ox,target[1]-oy))
            config=post('hud',{})['dock']
            assert config['monitor']==m['Device'] and config['edge']==edge and abs(config['offset']-.5)<.002, (m['Device'],edge,config['monitor'],config['edge'],config['offset'],target,ox,oy)
    print('PASS two real displays, eight synthetic Win32 button drags, four edges',flush=True)
    post('hud',dict(through=True,hidden=True,mode='classic',monitor=''))

def seed_load(home):
    sessions, timeline = {}, {}
    stamp = int(time.time()*1000)
    for agent, directory in [('codex','.codex'),('claude','.claude'),('zcode','.zcode/cli'),('minimax-code','.minimax')]:
        (home/directory).mkdir(parents=True)
        for i in range(10):
            key=f'{agent}:test-{i}'
            sessions[key]=dict(key=key,agent=agent,sessionId=f'test-{i}',status='idle',
                               updatedAt=stamp-len(sessions),lastEventAt=stamp-i)
            timeline[key]=[dict(sessionKey=key,at=stamp-100+j,kind='test') for j in range(100)]
    (home/'state.json').write_text(json.dumps(dict(sessions=sessions,timeline=timeline)))

def image_layout(exe):
    # Locate the zero-filled tail of the PE data section (RVA, independent of ASLR).
    import struct
    with exe.open('rb') as stream:
        stream.seek(60)
        stream.seek(struct.unpack('<I', stream.read(4))[0])
        if stream.read(4)!=b'PE'+bytes(2): raise ValueError('expected PE')
        _,n,_,_,_,size,_=struct.unpack('<HHIIIHH',stream.read(20))
        stream.seek(size,1)
        for _ in range(n):
            name,vs,va,raw=struct.unpack_from('<8sIII',stream.read(40))
            if name.rstrip(bytes(1))==b'.data':
                return (exe.name.lower(),va+raw,va+vs)
    raise ValueError('no PE data section')

def region_summary(handle, pages, layout):
    """Resident pages of our isolated child, grouped by backing store. Never read memory contents."""
    import collections, ctypes, mmap
    class Region(ctypes.Structure):
        _fields_ = [('base',ctypes.c_size_t),('allocation',ctypes.c_size_t),
                    ('protect',ctypes.c_uint32),('partition',ctypes.c_uint16),
                    ('size',ctypes.c_size_t),('state',ctypes.c_uint32),
                    ('access',ctypes.c_uint32),('kind',ctypes.c_uint32)]
    info=Region()
    bytype=collections.Counter()
    files=collections.Counter()
    end=zero=backed=0
    exe,start,stop=layout
    for addr in sorted((entry >> 12)*mmap.PAGESIZE for entry in pages):
        if addr >= end:
            if not ctypes.windll.kernel32.VirtualQueryEx(handle,ctypes.c_void_p(addr),ctypes.byref(info),ctypes.sizeof(info)):
                continue
            end=info.base+info.size
            kind={0x1000000:'image',0x40000:'map',0x20000:'private'}.get(info.kind,'other')
            leaf=''
            if kind in ('map','image'):
                name=ctypes.create_unicode_buffer(1024)
                if ctypes.windll.psapi.GetMappedFileNameW(handle,ctypes.c_void_p(addr),name,1024):
                    leaf=Path(name.value).name
                else: leaf='anonymous-'+kind
        if kind=='image' and leaf.lower()==exe:
            if start <= addr-info.allocation < stop: zero+=1
            else: backed+=1
        bytype[kind]+=1
        if leaf: files[leaf]+=1
    bytype['exe-zero']=zero
    bytype['exe-rest']=backed
    # Keep the top eight mapped sizes without emitting file names.
    ranked = [('mapped-%d' % rank, n) for rank, (_, n) in enumerate(files.most_common(8), 1)]
    return ' '.join('%s=%.2f'%(k,n*mmap.PAGESIZE/1048576) for k,n in bytype.most_common()+ranked)

def handle_type_sampler(job, process):
    """One cached type catalog, one child-only snapshot per reported sample."""
    from collections import Counter
    unavailable = 'handle_types=unavailable'
    try:
        if __package__:
            from .check_webview_handles import PrivateJobCounters
        else:
            from check_webview_handles import PrivateJobCounters
        probe = PrivateJobCounters(job, process)
    except Exception:
        # Optional NT interfaces and x64 layouts vary across Windows builds.
        return lambda: unavailable

    def sample_types():
        try:
            # Do not call probe.sample(): it duplicates Process handles and
            # enumerates threads. Only kernel type labels and counts leave here.
            counts = Counter(probe.types.get(entry.index, 'Unknown')
                             for entry in probe._snapshot())
            return 'handle_types=' + json.dumps(counts, sort_keys=True, separators=(',', ':'))
        except Exception:
            # Never log exception details. Retry at the next reporting point.
            return unavailable
    return sample_types


def soak(post,sample,session,info,seconds,p,layout,interval=60,cycle=30,icons=100,catalog=False,
         sample_types=lambda: 'handle_types=unavailable'):
    import ctypes
    user=ctypes.windll.user32
    def resources():
        count=ctypes.c_ulong()
        handle=ctypes.c_void_p(int(p))
        assert ctypes.windll.kernel32.GetProcessHandleCount(handle,ctypes.byref(count))
        return [count.value] + [user.GetGuiResources(handle,k) for k in (0,1)]
    def working_pages():
        # Count only this child. PSAPI_WORKING_SET_BLOCK bit 8 marks shareable pages.
        handle = ctypes.c_void_p(int(p))
        for capacity in (32768, 131072, 524288):
            buf = (ctypes.c_size_t * (capacity + 1))()
            if ctypes.windll.psapi.QueryWorkingSet(handle, buf, ctypes.sizeof(buf)):
                private = sum(not (entry & 0x100) for entry in buf[1:buf[0]+1])
                import mmap
                return 'private/shareable MiB %.2f/%.2f' % (private*mmap.PAGESIZE/1048576, (buf[0]-private)*mmap.PAGESIZE/1048576) + ' ' + region_summary(handle,buf[1:buf[0]+1],layout)
        return 'working page breakdown unavailable'
    def check():
        r=session.get('http://127.0.0.1:%d/api/companion'%info['port'],
                      headers={'X-Orbit-Token':info['token']},timeout=4,allow_redirects=False)
        r.raise_for_status()
        summary=r.json()
        if catalog: assert len(summary['agents'])==10
        assert sum(a['count'] for a in summary['agents'])==40 and summary['working']>=1
    post('hooks/claude',dict(hook_event_name='UserPromptSubmit',session_id='test-0',prompt='synthetic'))
    check()
    post('hud',dict(hidden=False,through=True,mode='float',icons=icons))
    print('icons %d%% mode cycle %ds'%(icons,cycle),flush=True)
    print('40 synthetic sessions, 4000 events, one active; handles/GDI/USER',resources(),sample_types(),flush=True)
    a=sample()
    peak=a[2]
    for i in range(1,seconds+1):
        time.sleep(1)
        if i%5==0: check()
        if i%cycle==0:
            step=i//cycle
            mode=['float','classic','glass','mini','edge'][step%5]
            state=post('hud',dict(mode=mode,edge=['left','right','top','bottom'][step%4],scale=[.7,1.4][step%2]))
            assert state['dock']['mode']==mode and state['dock']['icons']==icons
        b=sample()
        peak=max(peak,b[2])
        if i%interval==0 or i==seconds or i in (1, 5, 15):
            # Keep the two independent handle readings adjacent, before the page walk.
            totals, types = resources(), sample_types()
            print('elapsed %.1fs CPU %.3f%% working %.2f MiB peak %.2f commit %.2f'%(
                b[0]-a[0],100*(b[1]-a[1])/(b[0]-a[0]),b[2],peak,b[3]),totals,working_pages(),types,flush=True)

def measure(exe, seconds, drag, load=False, interval=60, cycle=30, icons=100, catalog=False):
    build = Path(__file__).resolve().parents[1]/'.orbit-build-c'
    name = 'OrbitBench'+uuid.uuid4().hex
    desktop = win32service.CreateDesktop(name, 0, 0x1ff, None)
    with tempfile.TemporaryDirectory(dir=build) as temp:
        home = Path(temp)
        env = {k:v for k,v in os.environ.items() if k.upper() in
               ('PATH','WINDIR','SYSTEMROOT','COMSPEC','PATHEXT','PROCESSOR_ARCHITECTURE','SYSTEMDRIVE')}
        for key in ('HOME','USERPROFILE','APPDATA','LOCALAPPDATA','XDG_CONFIG_HOME','WEBVIEW2_USER_DATA_FOLDER','TEMP','TMP','ORBIT_DATA_DIR'):
            env[key] = temp
        (home/'hud.json').write_text('{"hidden":true}')
        if load: seed_load(home)
        if catalog:
            env["PATH"] = temp
            for cmd in ("gemini","cursor","copilot","opencode","qwen","dsh"):
                (home/(cmd+".cmd")).write_text("@exit /b 1")
            print("10-client synthetic inventory", flush=True)
        si = win32process.STARTUPINFO()
        si.lpDesktop = name
        exe = str(exe.resolve(strict=True))
        print('exe_sha256', hashlib.sha256(Path(exe).read_bytes()).hexdigest(), flush=True)
        job = win32job.CreateJobObject(None,name+'Job')
        p, thread, pid, _ = win32process.CreateProcess(exe, subprocess.list2cmdline(
            [exe,'serve','--no-tray','--no-browser']), None,None,False,0x08000004,env,temp,si)
        try:
            limits = win32job.QueryInformationJobObject(job,9)
            limits['BasicLimitInformation']['LimitFlags'] |= 0x2000
            win32job.SetInformationJobObject(job,9,limits)
            win32job.AssignProcessToJobObject(job,p)
            win32process.ResumeThread(thread)
            session = requests.Session()
            session.trust_env = False
            for _ in range(100):
                time.sleep(.1)
                if (home/'daemon.json').is_file():
                    break
            info = json.loads((home/'daemon.json').read_text())
            assert info['pid']==pid
            def post(path, payload):
                resp=session.post('http://127.0.0.1:%d/api/'%info['port']+path, json=payload,
                    headers={'X-Orbit-Token':info['token']},timeout=5,allow_redirects=False)
                assert resp.status_code==200
                return resp.json() if resp.content else None
            def sample():
                times=win32process.GetProcessTimes(p)
                mem=win32process.GetProcessMemoryInfo(p)
                return (time.monotonic(),(times['UserTime']+times['KernelTime'])/1e7,
                        mem['WorkingSetSize']/1048576,mem['PagefileUsage']/1048576)
            state=post('hud',{'through':True, 'hideFullscreen':False})
            print('screens',len(state['screens']),flush=True)
            if drag:
                check_drag(desktop,pid,post)
            sample_types = handle_type_sampler(job, p)
            if load: soak(post,sample,session,info,seconds,p,image_layout(Path(exe)),interval,cycle,icons,catalog,sample_types)
            for label,patch in [] if load else [('hidden',{}),('idle',{'hidden':False}),('reduced',{'still':True}),
                                ('edge',{'mode':'edge','still':False})]:
                post('hud',patch)
                time.sleep(2)
                rows=[sample()]
                for _ in range(seconds):
                    time.sleep(1)
                    rows.append(sample())
                a,b=rows[0],rows[-1]
                print(label, 'seconds %.1f one-core CPU %.3f%% working MiB %.2f -> %.2f peak %.2f commit MiB %.2f -> %.2f'%(
                    b[0]-a[0],100*(b[1]-a[1])/(b[0]-a[0]),a[2],b[2],max(r[2] for r in rows),a[3],b[3]),sample_types(),flush=True)
            post('shutdown',{})
            session.close()
            assert win32event.WaitForSingleObject(p,8000)==0
            with socket.socket() as s:
                assert s.connect_ex(('127.0.0.1',info['port']))!=0
                print('daemon exited, port released')
        finally:
            if win32event.WaitForSingleObject(p,0)!=0:
                win32api.TerminateProcess(p,1)
                win32event.WaitForSingleObject(p,5000)
            thread.Close()
            p.Close()
            job.Close()
            desktop.CloseDesktop()

if __name__=='__main__':
    cli=argparse.ArgumentParser()
    cli.add_argument('exe',type=Path)
    cli.add_argument('--seconds',type=int,default=60)
    cli.add_argument('--soak',action='store_true',help='exercise a generated session profile')
    cli.add_argument('--skip-drag',action='store_true')
    cli.add_argument('--interval', type=int, default=60)
    cli.add_argument('--cycle', type=int, default=30, help='seconds between isolated HUD mode changes during soak')
    cli.add_argument('--icons', type=int, default=100, help='icon opacity during soak, 35-100')
    cli.add_argument('--catalog',action='store_true',help='exercise all 10 installed roles during soak')
    args=cli.parse_args()
    if args.catalog and not args.soak: cli.error('--catalog requires --soak')
    if args.cycle<1 or not 35<=args.icons<=100: cli.error('invalid cycle or opacity')
    if args.interval < 1 or args.seconds < 1: cli.error('positive durations required')
    import ctypes
    # DPI_AWARENESS_CONTEXT is a pointer. A 32-bit -4 can be zero-extended on x64.
    u = ctypes.windll.user32
    pmv2 = ctypes.c_void_p(-4)
    u.SetProcessDpiAwarenessContext(pmv2)
    u.GetThreadDpiAwarenessContext.restype = ctypes.c_void_p
    if not u.AreDpiAwarenessContextsEqual(ctypes.c_void_p(u.GetThreadDpiAwarenessContext()), pmv2):
        if not u.SetThreadDpiAwarenessContext(pmv2):
            raise RuntimeError('test thread must use physical screen coordinates')
    print('test DPI', u.GetDpiForSystem(), 'PMv2', flush=True)
    measure(args.exe,args.seconds,not args.skip_drag,args.soak,args.interval,args.cycle,args.icons,args.catalog)
