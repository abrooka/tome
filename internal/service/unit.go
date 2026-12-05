package service

import (
	"fmt"
	"strconv"
	"strings"
)

// SystemdUnit renders the unit used by the Linux installer. readWrite lists
// the directories the service may modify when ProtectSystem=strict is set.
func SystemdUnit(binary, configPath, envFile, user string, readWrite []string) string {
	var b strings.Builder
	b.WriteString("[Unit]\n")
	b.WriteString("Description=TOME coordination server\n")
	b.WriteString("Documentation=https://github.com/abrooka/tome\n")
	b.WriteString("After=network-online.target\n")
	b.WriteString("Wants=network-online.target\n\n")
	b.WriteString("[Service]\n")
	b.WriteString("Type=simple\n")
	if user != "" {
		fmt.Fprintf(&b, "User=%s\n", user)
	}
	fmt.Fprintf(&b, "ExecStart=%s serve --config %s\n", strconv.Quote(binary), strconv.Quote(configPath))
	b.WriteString("Restart=on-failure\n")
	b.WriteString("RestartSec=2s\n")
	if envFile != "" {
		fmt.Fprintf(&b, "EnvironmentFile=-%s\n", envFile)
	}
	b.WriteString("NoNewPrivileges=true\n")
	b.WriteString("PrivateTmp=true\n")
	b.WriteString("ProtectSystem=strict\n")
	b.WriteString("ProtectHome=true\n")
	for _, dir := range readWrite {
		if dir == "" {
			continue
		}
		fmt.Fprintf(&b, "ReadWritePaths=%s\n", strconv.Quote(dir))
	}
	b.WriteString("LimitNOFILE=65536\n\n")
	b.WriteString("[Install]\n")
	b.WriteString("WantedBy=multi-user.target\n")
	return b.String()
}
