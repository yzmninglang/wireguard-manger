//go:build windows

package main

// Windows 上不做进程存活探测；-set-password 仅用于 Linux 部署环境。
func processAlive(pid int) bool { return true }
