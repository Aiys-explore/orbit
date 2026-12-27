"""Render a silent release demo using Orbit's own synthetic HUD frames."""
from pathlib import Path
from functools import lru_cache
import os, math, subprocess, tempfile
from PIL import Image, ImageDraw, ImageFont

ROOT = Path(__file__).resolve().parents[1]
os.chdir(ROOT)
BASE = ROOT / '.orbit-build-c'
BASE.mkdir(exist_ok=True)
OUT = Path(tempfile.mkdtemp(prefix='showcase-',dir=BASE))
print(OUT,flush=True)
FRAMES = OUT / 'frames'
subprocess.run(['go','test','./internal/hud','-run','TestExportShowcase','-count=1'],env=dict(os.environ,ORBIT_SHOWCASE_DIR=str(FRAMES)),check=True)
W,H,FPS=1280,720,24
ink,blue,yellow,paper='#142949','#156BD6','#FFD153','#F4F9FF'
logo=Image.open('docs/brand/orbit-icon.png').convert('RGBA')
@lru_cache(None)
def font(size,bold): return ImageFont.truetype('msyhbd.ttc' if bold else 'msyh.ttc',size)
def text(d,x,y,s,size,col=ink,bold=True,anchor='lm'):
    f=font(size,bold)
    box=d.textbbox((x,y),s,font=f,anchor=anchor)
    assert box[0]>=0 and box[2]<W and box[1]>=0 and box[3]<H,(box,s)
    d.text((x,y),s,fill=col,font=f,anchor=anchor)
def panel(d,xy,fill,r=28,shadow=6):
    a,b,c,e=xy
    if shadow: d.rounded_rectangle((a+shadow,b+shadow,c+shadow,e+shadow),r,fill=ink)
    d.rounded_rectangle(xy,r,fill=fill,outline=ink,width=3)
def stamp(im,obj,x,y,scale=1):
    obj=obj.resize((round(obj.width*scale),round(obj.height*scale)),Image.Resampling.LANCZOS)
    im.paste(obj,(int(x-obj.width/2),int(y-obj.height/2)),obj)
@lru_cache(300)
def hud(mode,n=0):
    return Image.open(FRAMES/f'{mode}-{n:03}.png').convert('RGBA')
def base():
    im=Image.new('RGB',(W,H),paper);d=ImageDraw.Draw(im)
    for y in range(0,H,18):
        for x in range(0,W,18):d.ellipse((x,y,x+2,y+2),fill='#C5DFF8')
    stamp(im,logo,92,67,58/logo.width);text(d,135,66,'Orbit',40)
    text(d,1210,66,'WINDOWS   /   0.2.0',21,blue,True,'rm')
    return im
bg=base()
chapters=[('classic','经典胶囊','谁在忙，一眼就知道','工作进度和待审批数，留在桌面一角。'),('glass','轻透胶囊','让桌面透出来','底板 24%   /   描边 42%   /   角色 100%'),('float','悬浮角色','只留会动的小伙伴','移近鼠标，看看它们的眼睛。'),('mini','迷你气泡','把整队收进一颗气泡','悬停展开会话，点击气泡打开工作台。'),('edge','贴边隐藏','需要时，再探出头','移到边缘唤醒，移开后自动缩回。')]
labels=[x[1] for x in chapters]
def desktop(im,x,y,r,b):
    d=ImageDraw.Draw(im);panel(d,(x,y,r,b),'#B8E3FF',36,7)
    for a in range(x+30,r-26,16):
        for c in range(y+16,b-14,16):d.ellipse((a,c,a+2,c+2),fill='#90C9F0')
    for a,c,l in [(x+85,b-66,19),(r-100,y+58,14),(r-170,b-48,10)]:
        pts=[(a+int(math.cos(i*math.pi/4)*(l if i%2==0 else l*.35)),c+int(math.sin(i*math.pi/4)*(l if i%2==0 else l*.35))) for i in range(8)]
        d.polygon(pts,fill=yellow,outline=ink,width=2)
def pointer(d,x,y):
    d.polygon([(x,y),(x+7,y+40),(x+16,y+30),(x+27,y+46),(x+34,y+41),(x+23,y+26),(x+37,y+23)],fill='white',outline=ink,width=3)
def render(i):
    im=bg.copy();d=ImageDraw.Draw(im);s=i/FPS
    if i<300:
        k,n=divmod(i,60);m,title,line,sub=chapters[k]
        text(d,640,156,line,52,ink,True,'mm');text(d,640,221,sub,26,blue,False,'mm')
        desktop(im,104,283,1176,525)
        ease=1-(1-min(1,n/8))**3
        if m=='edge':
            stamp(im,hud('edge'),640,286+hud('edge').height,2) if n<21 or n>55 else stamp(im,hud('glass',n),640,355,1.56)
            pointer(d,645+int(max(0,21-n)*8+max(0,n-30)*10),306+int(max(0,21-n)*6+min(145,max(0,n-30)*13)))
        else:
            stamp(im,hud(m,n),640,408+22*(1-ease),(1.83 if k==0 else 2.04)*(.94+.06*ease))
            if m=='float':pointer(d,640+int(320*math.sin(n/10)),469)
        for j,name in enumerate(labels):
            cx=210+215*j;panel(d,(cx-96,578,cx+96,640),yellow if k==j else 'white',28,4 if k==j else 0)
            text(d,cx,607,name,25,ink,True,'mm')
    elif i<396:
        panel(d,(600,108,1206,650),'#DCEFFF',35);stamp(im,hud('panel'),905,380,1)
        text(d,80,222,'有审批，',54);text(d,80,301,'就在这里处理',54,blue)
        text(d,84,410,'鼠标悬停，展开任务详情。',27,ink,False)
        text(d,84,461,'点角色，回到对应会话。',27,ink,False)
        text(d,84,596,'原生 HUD   /   演示数据',21,blue)
        pointer(d,1012+int(109*max(0,1-(i-300)/35)),310+int(245*max(0,1-(i-300)/35)))
    else:
        text(d,640,159,'在 Magpie 里，打开 Orbit',50,ink,True,'mm')
        for j,(name,desc) in enumerate([('总览','会话、审批和最近任务'),('外观','形态、透明度与多屏停靠'),('用量','模型、预估费用和套餐额度')]):
            cx=250+j*390; y=278+int(16*(1-min(1,max(0,(i-396-j*6)/12)))**3)
            panel(d,(cx-177,y,cx+177,y+145),['#B8E3FF','#FFE18B','#FFFFFF'][j]);text(d,cx,y+45,name,33,ink,True,'mm');text(d,cx,y+100,desc,21,ink,False,'mm')
        stamp(im,hud('float',i%60),640,514,1.47)
        text(d,640,615,'独立使用，或作为 Magpie 第三方插件使用',27,ink,True,'mm')
    d.rounded_rectangle((68,683,68+round(1144*(i+1)/504),689),3,fill=blue)
    return im
proc=subprocess.Popen(['ffmpeg','-v','error','-y','-f','rawvideo','-pixel_format','rgb24','-video_size','1280x720','-framerate','24','-i','-','-an','-c:v','libx264','-threads','4','-crf','17','-pix_fmt','yuv420p','-movflags','+faststart',str(OUT/'orbit-0.2.0.mp4')],stdin=subprocess.PIPE)
preview=[]
try:
    for i in range(504):
        im=render(i);proc.stdin.write(im.tobytes())
        if i<300 and i%6==0:preview.append(im.resize((640,360),Image.Resampling.LANCZOS))
finally:
    proc.stdin.close();assert proc.wait()==0
preview[0].save(OUT/'orbit-modes.gif',save_all=True,append_images=preview[1:],duration=250,loop=0,optimize=True)
