# Abre a versao mais nova do programa que estiver na pasta "programa".
# Para atualizar: coloque o novo automacoes_vX.Y.Z.py dentro da pasta "programa" e abra o atalho de novo.
import re
import runpy
import sys
from pathlib import Path

aqui = Path(__file__).resolve().parent
prog = aqui / "programa"


def chave(p):
    m = re.search(r"(\d+(?:\.\d+)*)", p.stem.replace("automacoes", ""))
    return (tuple(int(x) for x in m.group(1).split(".")) if m else (0,), p.stat().st_mtime)


arqs = sorted(prog.glob("automacoes*.py"), key=chave, reverse=True)
if not arqs:
    print("Não achei o programa na pasta:", prog)
    input("Aperte Enter para fechar.")
    sys.exit(1)
sys.argv = [str(arqs[0])] + sys.argv[1:]
runpy.run_path(str(arqs[0]), run_name="__main__")
