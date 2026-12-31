//go:build !windows

package main

import "os/exec"

func esconder(c *exec.Cmd)    {}
func novoConsole(c *exec.Cmd) {}
func desanexar(c *exec.Cmd)   {}
