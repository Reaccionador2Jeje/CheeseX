//go:build darwin

package host

import (
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

func memory() (uint64, uint64, error) {
	totalOutput, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
	if err != nil {
		return 0, 0, fmt.Errorf("sysctl hw.memsize: %w", err)
	}
	total, err := strconv.ParseUint(strings.TrimSpace(string(totalOutput)), 10, 64)
	if err != nil || total == 0 {
		return 0, 0, fmt.Errorf("invalid hw.memsize value %q", strings.TrimSpace(string(totalOutput)))
	}

	vmOutput, err := exec.Command("vm_stat").Output()
	if err != nil {
		return 0, 0, fmt.Errorf("vm_stat: %w", err)
	}
	text := string(vmOutput)
	pageSize := uint64(0)
	pageSizePattern := regexp.MustCompile(`page size of ([0-9]+) bytes`)
	if match := pageSizePattern.FindStringSubmatch(text); len(match) == 2 {
		pageSize, _ = strconv.ParseUint(match[1], 10, 64)
	}
	if pageSize == 0 {
		return 0, 0, fmt.Errorf("could not determine vm_stat page size")
	}

	var availablePages uint64
	for _, line := range strings.Split(text, "\n") {
		separator := strings.IndexByte(line, ':')
		if separator < 0 {
			continue
		}
		name := strings.TrimSpace(line[:separator])
		switch name {
		case "Pages free", "Pages inactive", "Pages speculative", "Pages purgeable":
			value := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line[separator+1:]), "."))
			value = strings.ReplaceAll(value, ".", "")
			value = strings.ReplaceAll(value, ",", "")
			pages, parseErr := strconv.ParseUint(value, 10, 64)
			if parseErr == nil {
				availablePages += pages
			}
		}
	}
	return total, availablePages * pageSize, nil
}
