//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// Tudo aqui usa chamadas diretas ao Windows (sem PowerShell), para o instalador
// fazer só o que precisa e de forma transparente.

type guid struct {
	D1 uint32
	D2 uint16
	D3 uint16
	D4 [8]byte
}

var (
	clsidShellLink  = guid{0x00021401, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellLinkW   = guid{0x000214F9, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPersistFile  = guid{0x0000010B, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	fidPrograms     = guid{0xA77F5D77, 0x2E2B, 0x44C3, [8]byte{0xA6, 0xA2, 0xAB, 0xA6, 0x01, 0x05, 0x4A, 0x51}}
	fidCommonProgs  = guid{0x0139D44E, 0x6AFE, 0x49F2, [8]byte{0x86, 0x90, 0x3D, 0xAF, 0xCA, 0xE6, 0xFF, 0xB8}}
	fidDesktop      = guid{0xB4BFCC3A, 0xDB2C, 0x424C, [8]byte{0xB0, 0x29, 0x7F, 0xE9, 0x9A, 0x87, 0xC6, 0x41}}
	fidPublicDesk   = guid{0xC4AA340D, 0xF20F, 0x4863, [8]byte{0xAF, 0xEF, 0xF8, 0x7E, 0xF2, 0xE6, 0xBA, 0x25}}
	ole32           = syscall.NewLazyDLL("ole32.dll")
	pCoInitializeEx = ole32.NewProc("CoInitializeEx")
	pCoUninit       = ole32.NewProc("CoUninitialize")
	pCoCreate       = ole32.NewProc("CoCreateInstance")
	pCoTaskMemFree  = ole32.NewProc("CoTaskMemFree")
	pKnownFolder    = shell32.NewProc("SHGetKnownFolderPath")
	kernel32        = syscall.NewLazyDLL("kernel32.dll")
	pQueryImage     = kernel32.NewProc("QueryFullProcessImageNameW")
)

func pastaConhecida(id *guid) (string, error) {
	var p *uint16
	r, _, _ := pKnownFolder.Call(uintptr(unsafe.Pointer(id)), 0, 0, uintptr(unsafe.Pointer(&p)))
	if r != 0 || p == nil {
		return "", fmt.Errorf("SHGetKnownFolderPath falhou (0x%x)", r)
	}
	defer pCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	return syscall.UTF16ToString((*[1 << 16]uint16)(unsafe.Pointer(p))[:]), nil
}

// pastasAtalhos devolve a pasta do Menu Iniciar (Programas) e a da Area de trabalho.
func pastasAtalhos(todos bool) (menu, desk string, err error) {
	im, id := &fidPrograms, &fidDesktop
	if todos {
		im, id = &fidCommonProgs, &fidPublicDesk
	}
	if menu, err = pastaConhecida(im); err != nil {
		return
	}
	desk, err = pastaConhecida(id)
	return
}

func vt(obj uintptr, i int) uintptr {
	tab := *(*uintptr)(unsafe.Pointer(obj))
	return *(*uintptr)(unsafe.Pointer(tab + uintptr(i)*unsafe.Sizeof(uintptr(0))))
}

func u16(s string) uintptr {
	p, _ := syscall.UTF16PtrFromString(s)
	return uintptr(unsafe.Pointer(p))
}

type atalho struct{ caminho, alvo, args, pasta, icone, descricao string }

func criarAtalho(a atalho) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pCoInitializeEx.Call(0, 2) // apartamento unico
	defer pCoUninit.Call()
	var link uintptr
	r, _, _ := pCoCreate.Call(uintptr(unsafe.Pointer(&clsidShellLink)), 0, 1, uintptr(unsafe.Pointer(&iidShellLinkW)), uintptr(unsafe.Pointer(&link)))
	if r != 0 || link == 0 {
		return fmt.Errorf("CoCreateInstance falhou (0x%x)", r)
	}
	defer syscall.Syscall(vt(link, 2), 1, link, 0, 0)
	set := func(i int, v string) error {
		r, _, _ := syscall.Syscall(vt(link, i), 2, link, u16(v), 0)
		if r != 0 {
			return fmt.Errorf("IShellLink[%d] falhou (0x%x)", i, r)
		}
		return nil
	}
	if err := set(20, a.alvo); err != nil { // SetPath
		return err
	}
	if a.args != "" {
		if err := set(11, a.args); err != nil { // SetArguments
			return err
		}
	}
	if a.pasta != "" {
		if err := set(9, a.pasta); err != nil { // SetWorkingDirectory
			return err
		}
	}
	if a.descricao != "" {
		if err := set(7, a.descricao); err != nil { // SetDescription
			return err
		}
	}
	syscall.Syscall(vt(link, 15), 2, link, 7, 0) // SetShowCmd: minimizada (a janela do programa abre sozinha)
	if a.icone != "" {
		r, _, _ := syscall.Syscall(vt(link, 17), 3, link, u16(a.icone), 0) // SetIconLocation
		if r != 0 {
			return fmt.Errorf("SetIconLocation falhou (0x%x)", r)
		}
	}
	var pf uintptr
	r, _, _ = syscall.Syscall(vt(link, 0), 3, link, uintptr(unsafe.Pointer(&iidPersistFile)), uintptr(unsafe.Pointer(&pf)))
	if r != 0 || pf == 0 {
		return fmt.Errorf("IPersistFile indisponivel (0x%x)", r)
	}
	defer syscall.Syscall(vt(pf, 2), 1, pf, 0, 0)
	if err := os.MkdirAll(filepath.Dir(a.caminho), 0o755); err != nil {
		return err
	}
	r, _, _ = syscall.Syscall(vt(pf, 6), 3, pf, u16(a.caminho), 1) // Save
	if r != 0 {
		return fmt.Errorf("não consegui salvar %s (0x%x)", filepath.Base(a.caminho), r)
	}
	return nil
}

// criarAtalhosPrograma cria os atalhos do Menu Iniciar (e da Area de trabalho, se pedido).
func criarAtalhosPrograma(todos, desktop bool, nome, py, ini, progDir, ico, desinst, pasta string) error {
	menu, desk, err := pastasAtalhos(todos)
	if err != nil {
		return err
	}
	pm := filepath.Join(menu, nome)
	ini = `"` + ini + `"`
	lista := []atalho{
		{filepath.Join(pm, nome+".lnk"), py, ini, progDir, ico, "Abrir o programa"},
		{filepath.Join(pm, "Reparar.lnk"), py, ini + " --reparar", progDir, ico, "Conferir e baixar de novo o que faltar"},
		{filepath.Join(pm, "Desinstalar.lnk"), desinst, "--desinstalar", pasta, ico, "Remover o programa deste computador"},
	}
	if desktop {
		lista = append(lista, atalho{filepath.Join(desk, nome+".lnk"), py, ini, progDir, ico, "Abrir o programa"})
	}
	for _, a := range lista {
		if err := criarAtalho(a); err != nil {
			return err
		}
	}
	return nil
}

func removerAtalhosPrograma(todos bool, nome string) {
	menu, desk, err := pastasAtalhos(todos)
	if err != nil {
		return
	}
	os.Remove(filepath.Join(desk, nome+".lnk"))
	os.RemoveAll(filepath.Join(menu, nome))
}

// fecharProcessosEm encerra os programas cujo executavel esta dentro da pasta (o proprio instalador fica de fora).
func fecharProcessosEm(pasta string) {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer syscall.CloseHandle(snap)
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	prefixo := strings.ToLower(filepath.Clean(pasta)) + `\`
	eu := uint32(os.Getpid())
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		if e.ProcessID == eu || e.ProcessID == 0 {
			continue
		}
		h, er := syscall.OpenProcess(0x1001, false, e.ProcessID) // consultar + encerrar
		if er != nil {
			continue
		}
		var buf [1024]uint16
		n := uint32(len(buf))
		r, _, _ := pQueryImage.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
		if r != 0 && strings.HasPrefix(strings.ToLower(syscall.UTF16ToString(buf[:n])), prefixo) {
			syscall.TerminateProcess(h, 1)
		}
		syscall.CloseHandle(h)
	}
}
