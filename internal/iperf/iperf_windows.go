// Copyright 2019 Edgard Castro
// SPDX-License-Identifier: MIT

//go:build windows
// +build windows

package iperf

// GetIperfCmd returns the command name for iperf3 on Windows systems.
func GetIperfCmd() string {
	return "iperf3.exe"
}
