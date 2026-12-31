//go:build !windows

package main

import "errors"

func criarAtalhosPrograma(todos, desktop bool, nome, py, ini, progDir, ico, desinst, pasta string) error {
	return errors.New("só no Windows")
}
func removerAtalhosPrograma(todos bool, nome string) {}
func fecharProcessosEm(pasta string)                 {}
