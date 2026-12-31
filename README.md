# Luiz Paulo Automações

Programa local para Windows (janela própria, em português) com várias ferramentas: conversor de imagens, PDF e vídeo, tamanhos de pastas, Firewall, Cofre de pastas e Stream Deck.

## Instalar
Baixe **Setup_LuizPauloAutomacoes_v1.28.4.exe** (nesta página, em Releases ou na lista de arquivos) e execute. Não precisa de Python.

## Atualizações
O programa consulta o arquivo `versao.json` deste repositório ao abrir e avisa quando há versão nova.
**Só o dono pode ter permissão de escrita aqui**: o que for publicado neste repositório é instalado nos computadores dos usuários.

## Para o dono
- `app/`: código-fonte (`python build.py` gera `automacoes.py`)
- `instalador/`: instalador em Go (`GOOS=windows go build -ldflags "-s -w -H windowsgui"`)
- `tools/publicar_versao.py automacoes_vX.Y.Z.py . --notas "..."`: atualiza o `versao.json`
