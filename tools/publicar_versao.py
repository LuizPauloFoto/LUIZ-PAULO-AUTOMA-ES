"""Prepara uma versao para os usuarios receberem o aviso de atualizacao.

Uso:  python tools/publicar_versao.py automacoes_v1.28.0.py ../luiz-paulo-automa-es --notas "O que mudou"

Copia o arquivo para a pasta do repositorio publico, calcula o SHA-256 e escreve o versao.json.
Depois e so dar commit e push nesse repositorio publico: quem abrir o programa vera o aviso.
"""
import argparse, hashlib, json, re, shutil, sys
from pathlib import Path

BASE = "https://raw.githubusercontent.com/LuizPauloFoto/luiz-paulo-automa-es/main/"

ap = argparse.ArgumentParser()
ap.add_argument("arquivo")
ap.add_argument("destino")
ap.add_argument("--notas", default="")
a = ap.parse_args()
src, dst = Path(a.arquivo), Path(a.destino)
m = re.search(r'^VERSAO\s*=\s*"([^"]+)"', src.read_text(encoding="utf-8"), re.M)
if not m:
    sys.exit("Não achei VERSAO dentro do arquivo.")
ver = m.group(1)
if src.name != f"automacoes_v{ver}.py":
    sys.exit(f"O nome do arquivo deveria ser automacoes_v{ver}.py")
dst.mkdir(parents=True, exist_ok=True)
shutil.copy(src, dst / src.name)
sha = hashlib.sha256((dst / src.name).read_bytes()).hexdigest()
(dst / "versao.json").write_text(json.dumps({"versao": ver, "baixar": BASE + src.name, "sha256": sha, "notas": a.notas}, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
print("versao.json escrito:", ver, sha[:12], "…")
