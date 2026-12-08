//go:build linux || android

package host

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func memory() (uint64, uint64, error) {
	file, err := os.Open("/proc/meminfo")
	if err != nil { return 0, 0, err }
	defer file.Close()
	var total, available uint64
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 { continue }
		value, parseErr := strconv.ParseUint(fields[1], 10, 64)
		if parseErr != nil { continue }
		switch strings.TrimSuffix(fields[0], ":") {
		case "MemTotal": total = value * 1024
		case "MemAvailable": available = value * 1024
		}
	}
	if err := scanner.Err(); err != nil { return 0, 0, err }
	if total == 0 { return 0, 0, fmt.Errorf("MemTotal was not found in /proc/meminfo") }
	return total, available, nil
}
