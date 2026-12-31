//go:build !windows

package main

import "errors"

type valorReg struct {
	nome  string
	texto string
	num   uint32
	dword bool
}

func gravarChave(todos bool, sub string, vals []valorReg) error { return errors.New("só no Windows") }
func chaveExiste(todos bool, sub string) bool                   { return false }
func apagarChave(todos bool, sub string)                        {}
func souAdmin() bool                                            { return false }
func elevar(exe string, args []string) error                    { return errors.New("só no Windows") }
