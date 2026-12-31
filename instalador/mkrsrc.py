"""Gera rsrc_windows_amd64.syso (icone + manifesto) para o Go ligar dentro do .exe, sem ferramentas externas."""
import struct, sys

ico = open(sys.argv[1], 'rb').read()
saida = sys.argv[2]
manifesto = b'''<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="LuizPaulo.Automacoes.Instalador" version="1.0.0.0"/>
  <description>Instalador do Luiz Paulo Automacoes</description>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges>
    <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
  </requestedPrivileges></security></trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1"><application>
    <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
    <supportedOS Id="{1f676c76-80e1-4239-95bb-83d0f6d0da78}"/>
  </application></compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings>
    <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
    <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness>
  </windowsSettings></application>
</assembly>
'''
_, tipo, n = struct.unpack('<HHH', ico[:6])
imgs = []
for i in range(n):
    w, h, cores, res, planos, bits, tam, off = struct.unpack('<BBBBHHII', ico[6 + 16 * i: 22 + 16 * i])
    imgs.append((w, h, cores, planos, bits, ico[off:off + tam]))
# grupo de icones
grp = struct.pack('<HHH', 0, 1, n)
for i, (w, h, cores, planos, bits, dado) in enumerate(imgs):
    grp += struct.pack('<BBBBHHIH', w, h, cores, 0, planos or 1, bits or 32, len(dado), i + 1)
# (tipo, id, dados)
recursos = [(3, i + 1, d[5]) for i, d in enumerate(imgs)] + [(14, 1, grp), (24, 1, manifesto)]
tipos = {}
for t, i, d in recursos:
    tipos.setdefault(t, []).append((i, d))

def dir_(entradas):  # entradas: [(id, offset, eh_dir)]
    b = struct.pack('<IIHHHH', 0, 0, 0, 0, 0, len(entradas))
    for id_, off, eh in sorted(entradas):
        b += struct.pack('<II', id_, off | (0x80000000 if eh else 0))
    return b

# monta a arvore: raiz -> tipo -> id -> idioma -> entrada de dados
n_t = len(tipos)
ids = [(t, i, d) for t in sorted(tipos) for i, d in sorted(tipos[t])]
tam_dir = lambda k: 16 + 8 * k
off = tam_dir(n_t)                       # apos a raiz
off_tipo = {}
for t in sorted(tipos):
    off_tipo[t] = off
    off += tam_dir(len(tipos[t]))
off_id = {}
for t, i, d in ids:
    off_id[(t, i)] = off
    off += tam_dir(1)
off_dados_ent = {}
for t, i, d in ids:
    off_dados_ent[(t, i)] = off
    off += 16
off_blob = {}
for t, i, d in ids:
    off = (off + 7) & ~7
    off_blob[(t, i)] = off
    off += len(d)
total = (off + 3) & ~3
buf = bytearray(total)
p = 0
def poe(b):
    global p
    buf[p:p + len(b)] = b
    p += len(b)
poe(dir_([(t, off_tipo[t], True) for t in sorted(tipos)]))
for t in sorted(tipos):
    poe(dir_([(i, off_id[(t, i)], True) for i, _ in tipos[t]]))
for t, i, d in ids:
    poe(dir_([(0x0409, off_dados_ent[(t, i)], False)]))
relocs = []
for t, i, d in ids:
    relocs.append(p)
    poe(struct.pack('<IIII', off_blob[(t, i)], len(d), 0, 0))
for t, i, d in ids:
    o = off_blob[(t, i)]
    buf[o:o + len(d)] = d
# COFF
nreloc = len(relocs)
cab = 20 + 40
raw_off = cab
rel_off = raw_off + total
sim_off = rel_off + 10 * nreloc
hdr = struct.pack('<HHIIIHH', 0x8664, 1, 0, sim_off, 1, 0, 0)
sec = struct.pack('<8sIIIIIIHHI', b'.rsrc\0\0\0', 0, 0, total, raw_off, rel_off, 0, nreloc, 0, 0xC0000040)
rel = b''.join(struct.pack('<IIH', r, 0, 3) for r in relocs)         # ADDR32NB contra o simbolo 0
simbolo = struct.pack('<8sIhHBB', b'.rsrc\0\0\0', 0, 1, 0, 3, 1) + struct.pack('<IHHIHB3x', total, nreloc, 0, 0, 1, 0)
hdr = struct.pack('<HHIIIHH', 0x8664, 1, 0, sim_off, 2, 0, 0)
open(saida, 'wb').write(hdr + sec + bytes(buf) + rel + simbolo + struct.pack('<I', 4))
print('ok', len(imgs), 'icones,', total, 'bytes de recursos')
