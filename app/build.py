import re
s = open("server.py", encoding="utf-8").read()
s = re.sub(r'VERSAO = "[^"]*"', 'VERSAO = "%s"' % open("VERSAO.txt").read().strip(), s, count=1)
ui = open("ui.html", encoding="utf-8").read()
assert "'''" not in ui
dk = open("deck.html", encoding="utf-8").read() if __import__("os").path.exists("deck.html") else ""
assert "'''" not in dk
out = s + "UI_HTML = r'''" + ui + "'''\n\nDECK_HTML = r'''" + dk + "'''\n\n" + open("tail.txt", encoding="utf-8").read()
open("automacoes.py", "w", encoding="utf-8").write(out)
print("ok", len(out))
