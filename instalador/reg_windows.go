//go:build windows

package main

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

var (
	advapi          = syscall.NewLazyDLL("advapi32.dll")
	pRegCreateKeyEx = advapi.NewProc("RegCreateKeyExW")
	pRegSetValueEx  = advapi.NewProc("RegSetValueExW")
	pRegDeleteTree  = advapi.NewProc("RegDeleteTreeW")
)

const (
	keyWrite = 0x20006 // KEY_SET_VALUE | KEY_CREATE_SUB_KEY
	regSZ    = 1
	regDWORD = 4
)

type valorReg struct {
	nome  string
	texto string
	num   uint32
	dword bool
}

// gravarChaveHKCU cria (ou atualiza) uma chave em HKEY_CURRENT_USER e grava os valores, direto pela API do Windows.
func gravarChave(todos bool, sub string, vals []valorReg) error {
	p, err := syscall.UTF16PtrFromString(sub)
	if err != nil {
		return err
	}
	var h syscall.Handle
	var disp uint32
	r, _, _ := pRegCreateKeyEx.Call(raiz(todos), uintptr(unsafe.Pointer(p)), 0, 0, 0, keyWrite, 0, uintptr(unsafe.Pointer(&h)), uintptr(unsafe.Pointer(&disp)))
	if r != 0 {
		return fmt.Errorf("RegCreateKeyEx: %w", syscall.Errno(r))
	}
	defer syscall.RegCloseKey(h)
	for _, v := range vals {
		n, _ := syscall.UTF16PtrFromString(v.nome)
		if v.dword {
			x := v.num
			r, _, _ = pRegSetValueEx.Call(uintptr(h), uintptr(unsafe.Pointer(n)), 0, regDWORD, uintptr(unsafe.Pointer(&x)), 4)
		} else {
			u, _ := syscall.UTF16FromString(v.texto)
			r, _, _ = pRegSetValueEx.Call(uintptr(h), uintptr(unsafe.Pointer(n)), 0, regSZ, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)*2))
		}
		if r != 0 {
			return fmt.Errorf("RegSetValueEx(%s): %w", v.nome, syscall.Errno(r))
		}
	}
	return nil
}

func chaveExiste(todos bool, sub string) bool {
	p, _ := syscall.UTF16PtrFromString(sub)
	var h syscall.Handle
	if syscall.RegOpenKeyEx(syscall.Handle(raiz(todos)), p, 0, 0x20019, &h) != nil {
		return false
	}
	syscall.RegCloseKey(h)
	return true
}

func apagarChave(todos bool, sub string) {
	p, _ := syscall.UTF16PtrFromString(sub)
	pRegDeleteTree.Call(raiz(todos), uintptr(unsafe.Pointer(p)))
}

func raiz(todos bool) uintptr {
	if todos {
		return uintptr(syscall.HKEY_LOCAL_MACHINE)
	}
	return uintptr(syscall.HKEY_CURRENT_USER)
}

var (
	shell32        = syscall.NewLazyDLL("shell32.dll")
	pIsUserAnAdmin = shell32.NewProc("IsUserAnAdmin")
	pShellExecuteW = shell32.NewProc("ShellExecuteW")
)

func souAdmin() bool {
	r, _, _ := pIsUserAnAdmin.Call()
	return r != 0
}

// elevar reabre um programa pedindo permissao de administrador (janela azul do Windows).
func elevar(exe string, args []string) error {
	var partes []string
	for _, a := range args {
		partes = append(partes, `"`+a+`"`)
	}
	verbo, _ := syscall.UTF16PtrFromString("runas")
	arq, _ := syscall.UTF16PtrFromString(exe)
	par, _ := syscall.UTF16PtrFromString(strings.Join(partes, " "))
	r, _, _ := pShellExecuteW.Call(0, uintptr(unsafe.Pointer(verbo)), uintptr(unsafe.Pointer(arq)), uintptr(unsafe.Pointer(par)), 0, 1)
	if r <= 32 {
		return fmt.Errorf("ShellExecute devolveu %d", r)
	}
	return nil
}
