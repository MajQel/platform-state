import re, sys, html
src = open(sys.argv[1], encoding='utf-8').read()
def c256(n):
    n = int(n)
    base = ['#000000','#cd0000','#00cd00','#cdcd00','#0000ee','#cd00cd','#00cdcd','#e5e5e5','#7f7f7f','#ff0000','#00ff00','#ffff00','#5c5cff','#ff00ff','#00ffff','#ffffff']
    if n < 16: return base[n]
    if n < 232:
        n -= 16; r, g, b = n // 36, (n // 6) % 6, n % 6
        f = lambda v: 0 if v == 0 else 55 + v * 40
        return '#%02x%02x%02x' % (f(r), f(g), f(b))
    v = 8 + (n - 232) * 10
    return '#%02x%02x%02x' % (v, v, v)
ICON = {'':'✔','':'⚠','':'✘','':'≡','':'◍','':'⛓','':'⚙','':'▣','':'⛁','':'▦','':'▤','':'▥','':'◉','':'▮'}
fg = bg = None; bold = False
out = []
for tok in re.split(r'(\x1b\[[0-9;?]*[A-Za-z])', src):
    if tok.startswith('\x1b['):
        if not tok.endswith('m'): continue
        p = tok[2:-1].split(';') if tok[2:-1] else ['0']
        i = 0
        while i < len(p):
            x = p[i]
            if x in ('0', ''): fg = bg = None; bold = False
            elif x == '1': bold = True
            elif x == '38' and p[i+1] == '5': fg = c256(p[i+2]); i += 2
            elif x == '48' and p[i+1] == '5': bg = c256(p[i+2]); i += 2
            i += 1
        continue
    for ch in tok:
        if ch == '\n': out.append('\n'); continue
        st = []
        cls = ''
        if ch in ('', ''):
            col = fg or '#d0d0d0'
            cls = 'capl' if ch == '' else 'capr'
            st.append('background:%s' % col)
            if bg: st.append('box-shadow:0 0 0 0 %s' % bg)
            out.append('<span class="%s" style="%s"> </span>' % (cls, ';'.join(st)))
            continue
        ch = ICON.get(ch, ch)
        if fg: st.append('color:%s' % fg)
        if bg: st.append('background:%s' % bg)
        if bold: st.append('font-weight:bold')
        e = html.escape(ch)
        out.append('<span style="%s">%s</span>' % (';'.join(st), e) if st else e)
body = ''.join(out)
print('''<!DOCTYPE html><html><head><meta charset="utf-8"><style>
body{margin:0;background:#0f1115}
.term{display:inline-block;margin:0;padding:18px 22px 20px;background:#14171c;border-radius:10px;
 box-shadow:0 0 0 1px #2a2f37}
.bar{height:28px;display:flex;gap:8px;align-items:center;padding:0 0 10px}
.bar i{width:12px;height:12px;border-radius:50%;display:inline-block}
pre{margin:0;font:15px/1.35 "DejaVu Sans Mono",monospace;color:#d0d0d0}
pre span{display:inline-block;width:1ch;height:1.35em;vertical-align:top;text-align:center}
.capl{border-radius:1em 0 0 1em}.capr{border-radius:0 1em 1em 0}
</style></head><body><div class="term"><div class="bar"><i style="background:#ff5f57"></i><i style="background:#febc2e"></i><i style="background:#28c840"></i></div><pre>''' + body + '</pre></div></body></html>')
