// Orbit original status characters. Each composition occupies one 72-unit
// cell. Export the same geometry to the native/workbench sprites and the
// Magpie strip. No client app or external artwork is required.
const path = require('node:path')
const fs = require('node:fs')
const {chromium} = require('playwright-core')
const root = path.resolve(__dirname, '..')
const svg = (width, body) => `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="72" viewBox="0 0 ${width} 72">${body}</svg>`
const eyes = (y,scale=1) => `<g transform="translate(36 ${y}) scale(${scale})" fill="#132039"><rect x="-8" y="-4.7" width="5.2" height="9.4" rx="2.6"/><rect x="2.8" y="-4.7" width="5.2" height="9.4" rx="2.6"/></g>`
const heads = {
  gemini: {
    face:eyes(36),
    art:`<defs>
      <linearGradient id="sky" x1="0" y1="0" x2=".87" y2="1">
        <stop stop-color="#35b6ff"/><stop offset=".54" stop-color="#4386ff"/><stop offset="1" stop-color="#384bea"/>
      </linearGradient>
      <radialGradient id="ray" cx="0" cy=".32" r=".56">
        <stop stop-color="#ffbe10"/><stop offset=".38" stop-color="#ffbc1a"/><stop offset=".82" stop-color="#ffad26" stop-opacity="0"/>
      </radialGradient>
      <linearGradient id="flare" x1=".51" y1="0" x2=".48" y2=".47">
        <stop stop-color="#f44137"/><stop offset=".4" stop-color="#f54d51"/><stop offset=".76" stop-color="#de4a99" stop-opacity=".53"/><stop offset="1" stop-color="#b25dcc" stop-opacity="0"/>
      </linearGradient>
      <radialGradient id="leaf" cx=".15" cy=".86" r=".51">
        <stop offset=".36" stop-color="#21ba6a"/><stop offset=".62" stop-color="#10b49c"/><stop offset="1" stop-color="#16c7d7" stop-opacity="0"/>
      </radialGradient>
      <path id="spark" d="M33 6Q36 -1 39 6C44 21 51 28 66 33Q73 36 66 39C51 44 44 51 39 66Q36 73 33 66C28 51 21 44 6 39Q-1 36 6 33C21 28 28 21 33 6Z"/>
    </defs>
    <g transform="translate(2.52 2.52) scale(.93)"><use href="#spark" fill="url(#sky)"/><use href="#spark" fill="url(#flare)"/>
    <use href="#spark" fill="url(#leaf)"/><use href="#spark" fill="url(#ray)"/></g>`
  },
  cursor: {
    face:eyes(37),
    art:`<path fill="#aeb3bb" d="M32 5Q36 2.7 40 5L61 17Q65 19 65 24V48Q65 52 61 54.5L40 67Q36 69.5 32 67L11 54.5Q7 52 7 48V24Q7 19 11 17Z"/>
    <path fill="#222326" d="M37 7L61 20Q63 21 63 24V48Q63 51 60 53L39 65Q36 67 33 65L11 52Q9 51 9 48V22Z"/>
    <path fill="#43474e" d="M9 22L35 8L36 65L11 51Q9 50 9 47Z"/>
    <path fill="#25262b" d="M10 21L33 7Q36 5 39 7L61 21L36 34Z"/>
    <path fill="#222326" d="M10 21L61 20L37 34L36 64Z"/>
    <path fill="#eceef0" d="M11 21L61 21L47 42L36 62Z"/>
    <path fill="#888e98" d="M47 42L61 21L61 51Z"/>`
  },
  opencode: {
    face:eyes(40,.98),
    art:`<path fill="#cecac5" d="M14 6H58Q62 6 62 10V62Q62 66 58 66H14Q10 66 10 62V10Q10 6 14 6Z"/>
    <path fill="#292725" d="M15 8H57Q60 8 60 11V61Q60 64 57 64H15Q12 64 12 61V11Q12 8 15 8Z"/>
    <path fill="#777471" d="M22 18H50V54H22Z"/>
    <path fill="#f1efea" d="M22 26H50V54H22Z"/>
    `
  },
  copilot: {
    face:eyes(43,.98),
    art:`<path fill="#b4bcca" d="M9 28Q9 6 36 6T63 28L69 33V48L62 52Q36 76 10 52L3 48V33Z"/>
    <path fill="#1e2530" d="M10 31C10 13 17 8 36 8S62 13 62 31Q67 31 67 36V45Q67 50 61 50Q36 74 11 50Q5 50 5 45V36Q5 31 10 31Z"/>
    <path fill="#e9edf2" d="M17 32Q26 37 36 31Q46 37 55 32V46Q55 50 51 52Q36 62 21 52Q17 50 17 46Z"/>
    <path fill="#f3f6fb" d="M15 24Q15 13 29 14Q35 14 33 22L31 26Q30 29 24 29H18Q15 29 15 24ZM57 24Q57 13 43 14Q37 14 39 22L41 26Q42 29 48 29H54Q57 29 57 24Z"/>
    <path fill="#9aaec8" d="M15 25L28 14H30Q35 14 33 22L31 26Q30 29 24 29H18Q15 29 15 25ZM42 27L54 17Q57 20 57 25Q57 29 54 29H48Q44 29 42 27Z"/>`
  },
  qwen: {
    face:eyes(36),
    art:`<defs><linearGradient id="violet" x1=".15" y1="0" x2=".8" y2="1"><stop stop-color="#825aff"/><stop offset=".45" stop-color="#906cff"/><stop offset="1" stop-color="#5836eb"/></linearGradient></defs>
    <path fill="url(#violet)" d="M17 11Q18 6 23 7L36 11L49 7Q54 6 55 11L58 23L68 33Q71 36 68 39L58 49L55 61Q54 66 49 65L36 61L23 65Q18 66 17 61L14 49L4 39Q1 36 4 33L14 23Z"/>
    ${[0,60,120,180,240,300].map((a,i)=>`<g transform="rotate(${a} 36 36)">
      <path fill="#5832dc" opacity=".72" d="M21 10L28 13L36 11L46 8L40 15L32 18Z"/>
      <path fill="#af99ff" d="M18 11L21 10L36 14.5L30.8 20L24 18L22 25L14.5 28Z"/>
      <path fill="#e3dcff" d="M21 13.5L33.5 17.4L30.8 20L24 18L22 25L18.5 26.4Z"/>
    </g>`).join('')}`
  }
}
async function draw(){
  const browser = await chromium.launch({channel:'msedge', args:['--disable-background-networking','--no-proxy-server']})
  try {
    const page = await browser.newPage()
    await page.route('**/*', route=>route.abort())
    for(const [id,{art}] of Object.entries(heads)){
      const png = await page.evaluate(async source=>{
        const image=new Image()
        image.src='data:image/svg+xml;charset=utf-8,'+encodeURIComponent(source)
        await image.decode()
        const canvas=document.createElement('canvas')
        canvas.width=canvas.height=256
        canvas.getContext('2d').drawImage(image,0,0,256,256)
        return canvas.toDataURL().split(',')[1]
      },svg(72,art))
      fs.writeFileSync(path.join(root,'internal/agentlogo/roles',id+'.png'), Buffer.from(png,'base64'))
    }
    const strip=Object.values(heads).map(({art,face},i)=>`<g transform="translate(${72*i} 0)">${art}${face}</g>`).join('\n')
    fs.writeFileSync(path.join(root,'magpie/page/monitors.svg'), svg(360,strip)+'\n')
    if (!process.argv[2]) return
    await page.setContent('<body style="margin:0"><style>section{display:flex;flex-direction:column;align-items:center;padding:15px;gap:16px}svg{height:auto}</style>'+
      ['#f9fcff','#172435'].map(bg=>'<section style="background:'+bg+'">'+[700,220,160,110].map(w=>svg(360,strip).replace('width="360"','width="'+w+'"').replace('height="72"','height="'+(w/5)+'"')).join('')+'</section>').join(''))
    await page.screenshot({path:process.argv[2],fullPage:true})
  }finally{await browser.close()}
}
draw().catch(e=>{console.error(e);process.exitCode=1})
