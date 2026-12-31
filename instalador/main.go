// Instalador do LUIZ PAULO AUTOMACOES.
// Um unico .exe: traz o programa dentro, baixa o Python oficial para uma pasta so do programa
// (sem mexer em nenhum Python que ja exista), cria atalhos e se registra para desinstalar pelo Windows.
// A janela e uma pagina HTML aberta em modo "aplicativo" (Edge/Chrome), com a mesma cara do programa.
package main

import (
	"archive/zip"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

//go:embed payload/*
var payload embed.FS

//go:embed ui.html
var uiHTML string

const (
	pyVer   = "3.12.10"
	nomeApp = "Luiz Paulo Automações"
)

type Estado struct {
	Modo   string  `json:"modo"` // instalar | desinstalar
	Fase   string  `json:"fase"` // inicio | ocupado | pronto | erro
	Pct    float64 `json:"pct"`
	Msg    string  `json:"msg"`
	Erro   string  `json:"erro"`
	Pasta  string  `json:"pasta"`
	Versao string  `json:"versao"`
	Dados  bool    `json:"dados"`
	Nota   string  `json:"nota"`
	// instalacao para todos os usuarios
	PastaTodos string `json:"pasta_todos"`
	Admin      bool   `json:"admin"`
}

var (
	mu        sync.Mutex
	st        = Estado{Fase: "inicio"}
	ultimoBip time.Time
	temBip    bool
	logArq    *os.File

	erroInicial string
)

func logf(f string, a ...any) {
	if logArq != nil {
		fmt.Fprintf(logArq, time.Now().Format("15:04:05 ")+f+"\n", a...)
	}
}

func prog(pct float64, msg string) {
	mu.Lock()
	st.Pct, st.Msg = pct, msg
	mu.Unlock()
	logf("[%3.0f%%] %s", pct, msg)
}

func teste() bool { return os.Getenv("LPA_TESTE") != "" }

func pastaPadrao() string {
	if p := os.Getenv("LPA_PASTA_PADRAO"); p != "" {
		return p
	}
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		return filepath.Join(d, "LuizPauloAutomacoes")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "LuizPauloAutomacoes")
}

func pastaTodos() string {
	if p := os.Getenv("LPA_PASTA_TODOS"); p != "" {
		return p
	}
	if d := os.Getenv("ProgramFiles"); d != "" {
		return filepath.Join(d, "Luiz Paulo Automacoes")
	}
	return `C:\Program Files\Luiz Paulo Automacoes`
}

func versaoEmbutida() (string, string) {
	es, _ := payload.ReadDir("payload")
	re := regexp.MustCompile(`^automacoes_?v?(\d+(?:\.\d+)*)\.py$`)
	nome, ver := "", ""
	for _, e := range es {
		if m := re.FindStringSubmatch(e.Name()); m != nil {
			nome, ver = e.Name(), m[1]
		}
	}
	return nome, ver
}

// ---------------------------------------------------------------- execucao de comandos
func rodar(timeout time.Duration, nome string, args ...string) (string, error) {
	c := exec.Command(nome, args...)
	esconder(c)
	var saida strings.Builder
	c.Stdout, c.Stderr = &saida, &saida
	if err := c.Start(); err != nil {
		return "", err
	}
	feito := make(chan error, 1)
	go func() { feito <- c.Wait() }()
	select {
	case err := <-feito:
		return saida.String(), err
	case <-time.After(timeout):
		_ = c.Process.Kill()
		return saida.String(), errors.New("demorou demais")
	}
}

func powershell(script string) (string, error) {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 0, len(u)*2)
	for _, x := range u {
		b = append(b, byte(x), byte(x>>8))
	}
	return rodar(3*time.Minute, "powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-EncodedCommand", base64.StdEncoding.EncodeToString(b))
}

func aspas(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// ---------------------------------------------------------------- download e arquivos
func baixar(url, dest string, p0, p1 float64, rotulo string) (string, error) {
	cli := &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 40 * time.Second, Proxy: http.ProxyFromEnvironment}}
	r, err := cli.Get(url)
	if err != nil {
		return "", fmt.Errorf("não consegui baixar %s (confira a internet): %v", rotulo, err)
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return "", fmt.Errorf("o download de %s falhou (código %d)", rotulo, r.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 128*1024)
	var feito int64
	ult := time.Now()
	for {
		n, e := r.Body.Read(buf)
		if n > 0 {
			f.Write(buf[:n])
			h.Write(buf[:n])
			feito += int64(n)
			if time.Since(ult) > 250*time.Millisecond && r.ContentLength > 0 {
				ult = time.Now()
				prog(p0+(p1-p0)*float64(feito)/float64(r.ContentLength), fmt.Sprintf("Baixando %s… %d de %d MB", rotulo, feito>>20, r.ContentLength>>20))
			}
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", fmt.Errorf("a internet caiu durante o download de %s: %v", rotulo, e)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func extrair(zipArq, dest string, p0, p1 float64) error {
	z, err := zip.OpenReader(zipArq)
	if err != nil {
		return err
	}
	defer z.Close()
	// se o python.exe nao estiver na raiz do zip, descarta a pasta de fora
	prefixo := ""
	for _, f := range z.File {
		if strings.EqualFold(filepath.Base(f.Name), "python.exe") {
			if d := filepath.ToSlash(filepath.Dir(filepath.FromSlash(f.Name))); d != "." {
				prefixo = d + "/"
			}
			break
		}
	}
	base, _ := filepath.Abs(dest)
	ult := time.Now()
	for i, f := range z.File {
		nome := strings.TrimPrefix(f.Name, prefixo)
		if nome == "" || strings.HasPrefix(f.Name, "..") {
			continue
		}
		alvo := filepath.Join(base, filepath.FromSlash(nome))
		if !strings.HasPrefix(alvo, base+string(os.PathSeparator)) && alvo != base {
			continue // nada de escapar da pasta
		}
		if f.FileInfo().IsDir() {
			os.MkdirAll(alvo, 0o755)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(alvo), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(alvo, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode()|0o600)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, rc)
		out.Close()
		rc.Close()
		if err != nil {
			return err
		}
		if time.Since(ult) > 250*time.Millisecond {
			ult = time.Now()
			prog(p0+(p1-p0)*float64(i)/float64(len(z.File)), "Descompactando o Python…")
		}
	}
	return nil
}

func copiar(de, para string) error {
	a, err := os.Open(de)
	if err != nil {
		return err
	}
	defer a.Close()
	os.MkdirAll(filepath.Dir(para), 0o755)
	b, err := os.Create(para)
	if err != nil {
		return err
	}
	defer b.Close()
	_, err = io.Copy(b, a)
	return err
}

// ---------------------------------------------------------------- Python proprio
func pyExe(py string) string  { return filepath.Join(py, "python.exe") }
func pywExe(py string) string { return filepath.Join(py, "pythonw.exe") }

func pythonFunciona(py string) bool {
	if _, err := os.Stat(pyExe(py)); err != nil {
		return false
	}
	if _, err := os.Stat(pywExe(py)); err != nil {
		return false
	}
	out, _ := rodar(time.Minute, pyExe(py), "-c", "import tkinter, ssl, sqlite3, ctypes; print('ok')")
	return strings.Contains(out, "ok") && !strings.Contains(out, "Error")
}

func pipFunciona(py string) bool {
	if _, err := rodar(time.Minute, pyExe(py), "-m", "pip", "--version"); err == nil {
		return true
	}
	rodar(3*time.Minute, pyExe(py), "-m", "ensurepip", "--default-pip")
	_, err := rodar(time.Minute, pyExe(py), "-m", "pip", "--version")
	return err == nil
}

type urlsPy struct{ zip, sha, exe string }

func fontesPython() urlsPy {
	if u := os.Getenv("LPA_PY_URL"); u != "" {
		return urlsPy{zip: u, sha: os.Getenv("LPA_PY_SHA"), exe: ""}
	}
	base := "https://www.python.org/ftp/python/" + pyVer + "/"
	if runtime.GOARCH == "386" || os.Getenv("PROCESSOR_ARCHITECTURE") == "x86" && os.Getenv("PROCESSOR_ARCHITEW6432") == "" {
		return urlsPy{base + "python-" + pyVer + "-win32.zip", "f586197958b300bfe2cdd538968a869a68c6c54a0a4658cc48d2fbc04ee87630", base + "python-" + pyVer + ".exe"}
	}
	return urlsPy{base + "python-" + pyVer + "-amd64.zip", "9dc4d0b051bfd5b881f10846ee023fd7cea8251871e78b6e8920e5630b15e3bb", base + "python-" + pyVer + "-amd64.exe"}
}

func pythonPeloZip(py, tmp string, f urlsPy) error {
	zipArq := filepath.Join(tmp, "lpa_python.zip")
	defer os.Remove(zipArq)
	h, err := baixar(f.zip, zipArq, 8, 45, "o Python")
	if err != nil {
		return err
	}
	if f.sha != "" && !strings.EqualFold(h, f.sha) {
		return errors.New("o arquivo do Python baixado não confere com o oficial")
	}
	os.RemoveAll(py)
	prog(46, "Descompactando o Python…")
	return extrair(zipArq, py, 46, 70)
}

func pythonPeloInstalador(py, tmp string, f urlsPy) error {
	if f.exe == "" {
		return errors.New("sem segundo método")
	}
	exe := filepath.Join(tmp, "lpa_python_setup.exe")
	lay := filepath.Join(tmp, "lpa_python_layout")
	defer os.Remove(exe)
	defer os.RemoveAll(lay)
	if _, err := baixar(f.exe, exe, 8, 40, "o instalador do Python"); err != nil {
		return err
	}
	os.RemoveAll(lay)
	prog(42, "Preparando os arquivos do Python…")
	rodar(10*time.Minute, exe, "/layout", lay, "/quiet")
	os.RemoveAll(py)
	os.MkdirAll(py, 0o755)
	for i, n := range []string{"core", "exe", "lib", "tcltk", "pip"} {
		var msi string
		filepath.Walk(lay, func(p string, i os.FileInfo, e error) error {
			if e == nil && !i.IsDir() && strings.EqualFold(i.Name(), n+".msi") && msi == "" {
				msi = p
			}
			return nil
		})
		if msi == "" {
			return fmt.Errorf("faltou o pacote %s do Python", n)
		}
		prog(46+float64(i)*4, "Extraindo o Python ("+n+")…")
		if out, err := rodar(5*time.Minute, "msiexec", "/a", msi, "/qn", "TARGETDIR="+py); err != nil {
			return fmt.Errorf("não consegui extrair %s: %v %s", n, err, strings.TrimSpace(out))
		}
	}
	return nil
}

// ---------------------------------------------------------------- instalacao
type PedidoInst struct {
	Pasta   string `json:"pasta"`
	Desktop bool   `json:"desktop"`
	Todos   bool   `json:"todos"`
}

func instalar(p PedidoInst) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("erro inesperado: %v", r)
		}
	}()
	pasta := filepath.Clean(strings.TrimSpace(p.Pasta))
	if !filepath.IsAbs(pasta) || len(pasta) <= 3 {
		return errors.New("escolha uma pasta completa, por exemplo C:\\Programas\\LuizPaulo (não vale a raiz do disco)")
	}
	py := filepath.Join(pasta, "python")
	progDir := filepath.Join(pasta, "programa")
	if err := os.MkdirAll(progDir, 0o755); err != nil {
		return fmt.Errorf("não consegui criar a pasta %s: %v", pasta, err)
	}
	if p.Todos && !teste() && runtime.GOOS == "windows" {
		// todos os usuarios podem gravar aqui (atualizacao, bibliotecas e dados do programa)
		if out, e := rodar(time.Minute, "icacls", pasta, "/grant", "*S-1-5-32-545:(OI)(CI)M"); e != nil {
			return fmt.Errorf("não consegui liberar a pasta para os usuários: %s", strings.TrimSpace(out))
		}
	}
	tmp := os.TempDir()
	arqApp, ver := versaoEmbutida()
	if arqApp == "" {
		return errors.New("o instalador está sem o programa dentro (arquivo corrompido)")
	}
	f := fontesPython()

	prog(2, "Fechando o programa, se estiver aberto…")
	if !teste() && runtime.GOOS == "windows" {
		powershell(`Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.Path -and $_.Path.StartsWith(` + aspas(pasta) + `, [StringComparison]::OrdinalIgnoreCase) } | ForEach-Object { try { $_.Kill() } catch {} }; Start-Sleep -Milliseconds 800`)
	}

	prog(4, "Copiando o programa…")
	for _, a := range []struct{ de, para string }{
		{"payload/" + arqApp, filepath.Join(progDir, arqApp)},
		{"payload/iniciar.py", filepath.Join(pasta, "iniciar.py")},
		{"payload/luizpaulo.ico", filepath.Join(pasta, "luizpaulo.ico")},
	} {
		b, e := payload.ReadFile(a.de)
		if e != nil {
			return e
		}
		if e := os.WriteFile(a.para, b, 0o644); e != nil {
			return fmt.Errorf("não consegui gravar %s: %v", a.para, e)
		}
	}

	prog(6, "Conferindo o Python do programa…")
	if pythonFunciona(py) {
		prog(70, "O Python do programa já estava pronto.")
	} else {
		erro1 := pythonPeloZip(py, tmp, f)
		if erro1 != nil {
			logf("metodo 1: %v", erro1)
			prog(40, "O primeiro método não deu; tentando o outro…")
		}
		if erro1 != nil || !pythonFunciona(py) {
			erro2 := pythonPeloInstalador(py, tmp, f)
			if erro2 != nil {
				logf("metodo 2: %v", erro2)
			}
			if erro2 != nil || !pythonFunciona(py) {
				msg := "não consegui preparar o Python."
				if erro1 != nil {
					msg += " " + erro1.Error() + "."
				}
				return errors.New(msg + " Confira a internet e tente de novo.")
			}
		}
	}

	prog(74, "Preparando o instalador de bibliotecas (pip)…")
	if !pipFunciona(py) {
		return errors.New("o pip (instalador de bibliotecas do Python) não ficou funcionando")
	}

	prog(82, "Copiando o desinstalador…")
	if exe, e := os.Executable(); e == nil {
		copiar(exe, filepath.Join(pasta, "Desinstalar.exe"))
	}

	if !teste() && runtime.GOOS == "windows" {
		prog(86, "Criando os atalhos…")
		ico, ini := filepath.Join(pasta, "luizpaulo.ico"), filepath.Join(pasta, "iniciar.py")
		pastaMenu, pastaDesk := "Programs", "Desktop"
		if p.Todos {
			pastaMenu, pastaDesk = "CommonPrograms", "CommonDesktopDirectory"
		}
		desk := "$false"
		if p.Desktop {
			desk = "$true"
		}
		script := `$ErrorActionPreference='Stop'
$w = New-Object -ComObject WScript.Shell
function A($c,$t,$a,$d,$i,$x){ $s=$w.CreateShortcut($c); $s.TargetPath=$t; $s.Arguments=$a; $s.WorkingDirectory=$d; $s.IconLocation=$i; $s.Description=$x; $s.WindowStyle=7; $s.Save() }
$py=` + aspas(pyExe(py)) + `; $ini='"' + ` + aspas(ini) + ` + '"'; $d=` + aspas(progDir) + `; $ico=` + aspas(ico) + `
$menu = Join-Path ([Environment]::GetFolderPath('` + pastaMenu + `')) ` + aspas(nomeApp) + `
New-Item -ItemType Directory -Force $menu | Out-Null
A (Join-Path $menu ` + aspas(nomeApp+".lnk") + `) $py $ini $d $ico 'Abrir o programa'
A (Join-Path $menu 'Reparar.lnk') $py ($ini + ' --reparar') $d $ico 'Conferir e baixar de novo o que faltar'
A (Join-Path $menu 'Desinstalar.lnk') ` + aspas(filepath.Join(pasta, "Desinstalar.exe")) + ` '--desinstalar' ` + aspas(pasta) + ` $ico 'Remover o programa deste computador'
if (` + desk + `) { A (Join-Path ([Environment]::GetFolderPath('` + pastaDesk + `')) ` + aspas(nomeApp+".lnk") + `) $py $ini $d $ico 'Abrir o programa' }
`
		if out, e := powershell(script); e != nil {
			logf("atalhos: %v %s", e, out)
			return fmt.Errorf("não consegui criar os atalhos: %s", strings.TrimSpace(out))
		}

		prog(94, "Registrando na lista de programas do Windows…")
		if e := registrarNoWindows(pasta, ver, p.Todos); e != nil {
			logf("registro: %v", e)
			mu.Lock()
			st.Nota = "O programa foi instalado, mas não consegui colocá-lo na lista de Aplicativos do Windows. Para desinstalar, use o atalho Desinstalar do Menu Iniciar."
			mu.Unlock()
		}
	}
	if p.Todos {
		os.WriteFile(filepath.Join(pasta, "todos.flag"), []byte("1"), 0o644)
	}
	prog(100, "Instalação concluída.")
	return nil
}

func tamanhoKB(pasta string) uint32 {
	var t int64
	filepath.Walk(pasta, func(_ string, i os.FileInfo, e error) error {
		if e == nil && !i.IsDir() {
			t += i.Size()
		}
		return nil
	})
	return uint32(t / 1024)
}

// registrarNoWindows faz o programa aparecer em Configuracoes > Aplicativos (e em "Adicionar ou remover programas").
func registrarNoWindows(pasta, ver string, todos bool) error {
	sub := `Software\Microsoft\Windows\CurrentVersion\Uninstall\LuizPauloAutomacoes`
	des := filepath.Join(pasta, "Desinstalar.exe")
	vals := []valorReg{
		{nome: "DisplayName", texto: nomeApp},
		{nome: "DisplayVersion", texto: ver},
		{nome: "Publisher", texto: "Luiz Paulo"},
		{nome: "InstallLocation", texto: pasta},
		{nome: "InstallDate", texto: time.Now().Format("20060102")},
		{nome: "DisplayIcon", texto: filepath.Join(pasta, "luizpaulo.ico")},
		{nome: "UninstallString", texto: `"` + des + `" --desinstalar`},
		{nome: "QuietUninstallString", texto: `"` + des + `" --desinstalar`},
		{nome: "EstimatedSize", dword: true, num: tamanhoKB(pasta)},
		{nome: "NoModify", dword: true, num: 1},
		{nome: "NoRepair", dword: true, num: 1},
	}
	if err := gravarChave(todos, sub, vals); err != nil {
		return err
	}
	if !chaveExiste(todos, sub) {
		return errors.New("o Windows não confirmou o registro")
	}
	return nil
}

// ---------------------------------------------------------------- desinstalacao
func desinstalar(pasta string, apagarDados bool) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("erro inesperado: %v", r)
		}
	}()
	if pasta == "" || !filepath.IsAbs(pasta) || len(filepath.Clean(pasta)) <= 3 {
		return errors.New("pasta de instalação inválida")
	}
	_, e0 := os.Stat(filepath.Join(pasta, "todos.flag"))
	todos := e0 == nil
	if !teste() && runtime.GOOS == "windows" {
		prog(10, "Fechando o programa…")
		powershell(`Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.Path -and $_.Path.StartsWith(` + aspas(pasta) + `, [StringComparison]::OrdinalIgnoreCase) } | ForEach-Object { try { $_.Kill() } catch {} }; Start-Sleep -Seconds 2`)

		prog(30, "Tirando os menus do botão direito…")
		out, _ := rodar(time.Minute, "reg", "query", `HKCU\Software\Classes\SystemFileAssociations`)
		for _, l := range strings.Split(out, "\n") {
			l = strings.TrimSpace(l)
			if strings.HasPrefix(strings.ToUpper(l), `HKEY_CURRENT_USER\`) {
				k := `HKCU\` + l[len(`HKEY_CURRENT_USER\`):]
				for _, c := range []string{"LuizPauloConverter", "LuizPauloConverterPdf", "LuizPauloConverterVideo"} {
					rodar(20*time.Second, "reg", "delete", k+`\shell\`+c, "/f")
				}
			}
		}
		prog(50, "Removendo atalhos e o registro…")
		pm, pd := "Programs", "Desktop"
		if todos {
			pm, pd = "CommonPrograms", "CommonDesktopDirectory"
		}
		powershell(`Remove-Item (Join-Path ([Environment]::GetFolderPath('` + pd + `')) ` + aspas(nomeApp+".lnk") + `) -Force -ErrorAction SilentlyContinue
Remove-Item (Join-Path ([Environment]::GetFolderPath('` + pm + `')) ` + aspas(nomeApp) + `) -Recurse -Force -ErrorAction SilentlyContinue`)
		apagarChave(todos, `Software\Microsoft\Windows\CurrentVersion\Uninstall\LuizPauloAutomacoes`)
	}
	prog(70, "Apagando os arquivos…")
	dados := filepath.Join(pasta, "programa", "dados")
	if apagarDados {
		os.RemoveAll(pasta)
	} else {
		es, _ := os.ReadDir(pasta)
		for _, e := range es {
			if e.Name() != "programa" {
				os.RemoveAll(filepath.Join(pasta, e.Name()))
			}
		}
		es, _ = os.ReadDir(filepath.Join(pasta, "programa"))
		for _, e := range es {
			if e.Name() != "dados" {
				os.RemoveAll(filepath.Join(pasta, "programa", e.Name()))
			}
		}
		if _, e := os.Stat(dados); e != nil {
			os.RemoveAll(pasta)
		}
	}
	if _, e := os.Stat(pasta); e == nil && apagarDados {
		return errors.New("algum arquivo está em uso; feche o programa e tente de novo")
	}
	mu.Lock()
	if !apagarDados {
		if _, e := os.Stat(dados); e == nil {
			st.Nota = "Seus dados foram mantidos em: " + dados
		}
	}
	mu.Unlock()
	prog(100, "Programa removido.")
	return nil
}

// ---------------------------------------------------------------- servidor e janela
func json_(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}

func comecar(fn func() error) {
	mu.Lock()
	if st.Fase == "ocupado" {
		mu.Unlock()
		return
	}
	st.Fase, st.Erro, st.Pct = "ocupado", "", 0
	mu.Unlock()
	go func() {
		err := fn()
		mu.Lock()
		if err != nil {
			st.Fase, st.Erro = "erro", err.Error()
			logf("ERRO: %v", err)
		} else {
			st.Fase = "pronto"
		}
		mu.Unlock()
	}()
}

func servidor(modo, pasta string) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Println("não consegui abrir a porta:", err)
		os.Exit(1)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, uiHTML)
	})
	mux.HandleFunc("/ico", func(w http.ResponseWriter, r *http.Request) {
		b, _ := payload.ReadFile("payload/logo.png")
		w.Header().Set("Content-Type", "image/png")
		w.Write(b)
	})
	mux.HandleFunc("/api/estado", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		s := st
		mu.Unlock()
		json_(w, s)
	})
	mux.HandleFunc("/api/vivo", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ultimoBip, temBip = time.Now(), true
		mu.Unlock()
		json_(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/instalar", func(w http.ResponseWriter, r *http.Request) {
		var p PedidoInst
		json.NewDecoder(r.Body).Decode(&p)
		mu.Lock()
		st.Pasta = p.Pasta
		mu.Unlock()
		if p.Todos && !teste() && !souAdmin() {
			args := []string{"--auto", "--todos", "--pasta", p.Pasta}
			if !p.Desktop {
				args = append(args, "--sem-desktop")
			}
			exe, _ := os.Executable()
			comecar(func() error {
				prog(5, "Aguardando a permissão de administrador…")
				if err := elevar(exe, args); err != nil {
					return errors.New("sem a permissão de administrador não dá para instalar para todos os usuários. Escolha \"Só para mim\" ou tente de novo")
				}
				prog(10, "Continuando na janela com permissão de administrador…")
				time.Sleep(1500 * time.Millisecond)
				sair(0)
				return nil
			})
			json_(w, map[string]bool{"ok": true})
			return
		}
		comecar(func() error { return instalar(p) })
		json_(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/desinstalar", func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			Apagar bool `json:"apagar"`
		}
		json.NewDecoder(r.Body).Decode(&p)
		comecar(func() error { return desinstalar(pasta, p.Apagar) })
		json_(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/zerar", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if st.Fase != "ocupado" {
			st.Fase, st.Erro, st.Pct = "inicio", "", 0
		}
		mu.Unlock()
		json_(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/abrir", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		p := st.Pasta
		mu.Unlock()
		if !teste() {
			if _, e := os.Stat(filepath.Join(p, "todos.flag")); e == nil && souAdmin() {
				// instalador elevado: abre pelo atalho via Explorer, para o programa rodar como usuario comum
				lnk := filepath.Join(os.Getenv("ProgramData"), `Microsoft\Windows\Start Menu\Programs`, nomeApp, nomeApp+".lnk")
				exec.Command("explorer.exe", lnk).Start()
			} else {
				py := filepath.Join(p, "python")
				c := exec.Command(pyExe(py), filepath.Join(p, "iniciar.py"))
				c.Dir = filepath.Join(p, "programa")
				novoConsole(c)
				c.Start()
			}
		}
		json_(w, map[string]bool{"ok": true})
		go func() { time.Sleep(1200 * time.Millisecond); sair(0) }()
	})
	mux.HandleFunc("/api/fechar", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ocupado := st.Fase == "ocupado"
		mu.Unlock()
		json_(w, map[string]bool{"ok": !ocupado})
		if !ocupado {
			go func() { time.Sleep(300 * time.Millisecond); sair(0) }()
		}
	})
	go http.Serve(ln, mux)
	// sai sozinho se a janela for fechada (a pagina avisa a cada 2 s) e nao houver trabalho em andamento
	go func() {
		inicio := time.Now()
		for {
			time.Sleep(2 * time.Second)
			mu.Lock()
			ocupado, bip, quando := st.Fase == "ocupado", temBip, ultimoBip
			mu.Unlock()
			if ocupado {
				continue
			}
			if (bip && time.Since(quando) > 12*time.Second) || (!bip && time.Since(inicio) > 90*time.Second) {
				sair(0)
			}
		}
	}()
	return "http://" + ln.Addr().String() + "/"
}

func sair(cod int) {
	if logArq != nil {
		logArq.Close()
	}
	os.Exit(cod)
}

func abrirJanela(url string) {
	if os.Getenv("LPA_NAOABRIR") != "" {
		fmt.Println("URL:", url)
		return
	}
	var cands []string
	for _, v := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		if d := os.Getenv(v); d != "" {
			cands = append(cands, filepath.Join(d, `Microsoft\Edge\Application\msedge.exe`), filepath.Join(d, `Google\Chrome\Application\chrome.exe`))
		}
	}
	perfil := filepath.Join(os.TempDir(), "lpa_instalador_perfil")
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			cmd := exec.Command(c, "--app="+url, "--window-size=720,640", "--user-data-dir="+perfil, "--no-first-run", "--no-default-browser-check", "--disable-extensions")
			if cmd.Start() == nil {
				return
			}
		}
	}
	rodar(10*time.Second, "rundll32", "url.dll,FileProtocolHandler", url)
}

func main() {
	arqLog := filepath.Join(os.TempDir(), "lpa_instalador.log")
	logArq, _ = os.OpenFile(arqLog, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	logf("---- início (%s)", strings.Join(os.Args[1:], " "))

	desinst := false
	real := false
	auto, autoTodos, semDesk := false, false, false
	pasta := ""
	for i, a := range os.Args[1:] {
		switch a {
		case "--auto":
			auto = true
		case "--todos":
			autoTodos = true
		case "--sem-desktop":
			semDesk = true
		case "--desinstalar", "/desinstalar":
			desinst = true
		case "--real":
			real = true
		case "--pasta":
			if i+2 < len(os.Args) {
				pasta = os.Args[i+2]
			}
		}
	}
	if desinst && !real {
		// roda uma copia de si mesmo a partir da pasta temporaria, para poder apagar a pasta de instalacao inteira
		exe, _ := os.Executable()
		p := filepath.Dir(exe)
		copia := filepath.Join(os.TempDir(), fmt.Sprintf("lpa_desinstalar_%d.exe", time.Now().UnixNano()%100000))
		if err := copiar(exe, copia); err == nil {
			if _, e := os.Stat(filepath.Join(p, "todos.flag")); e == nil && !souAdmin() && !teste() {
				if elevar(copia, []string{"--desinstalar", "--real", "--pasta", p}) == nil {
					return
				}
				erroInicial = "Para desinstalar a versão de todos os usuários é preciso a permissão de administrador."
			} else {
				c := exec.Command(copia, "--desinstalar", "--real", "--pasta", p)
				desanexar(c)
				if c.Start() == nil {
					return
				}
			}
		}
		real = true
		pasta = p
	}
	_, ver := versaoEmbutida()
	st.Versao = ver
	if desinst {
		if pasta == "" {
			exe, _ := os.Executable()
			pasta = filepath.Dir(exe)
		}
		st.Modo, st.Pasta = "desinstalar", pasta
		_, e := os.Stat(filepath.Join(pasta, "programa", "dados"))
		st.Dados = e == nil
	} else {
		st.Modo, st.Pasta = "instalar", pastaPadrao()
	}
	st.PastaTodos, st.Admin = pastaTodos(), souAdmin()
	if erroInicial != "" {
		st.Fase, st.Erro = "erro", erroInicial
	}
	url := servidor(st.Modo, pasta)
	abrirJanela(url)
	if auto && !desinst {
		pd := pastaPadrao()
		if autoTodos {
			pd = pastaTodos()
		}
		if pasta != "" {
			pd = pasta
		}
		st.Pasta = pd
		comecar(func() error { return instalar(PedidoInst{Pasta: pd, Desktop: !semDesk, Todos: autoTodos}) })
	}
	select {} // o encerramento vem das rotas /api/abrir e /api/fechar ou da janela fechada
}
