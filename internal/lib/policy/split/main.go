// Command split reads the published EasyList snapshot on stdin.
// Run in internal/lib/policy. Keep URL-shaped generichide exceptions with selectors.
package main

import (
	"bufio"
	"bytes"
	"log"
	"os"
	"strings"
)

func main() {
	var network, selectors bytes.Buffer
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(nil, 4<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		buf := &network
		if line != "" && line[0] != '!' && line[0] != '[' && cosmetic(line) {
			buf = &selectors
		}
		buf.WriteString(scanner.Text())
		buf.WriteByte('\n')
	}
	if err := scanner.Err(); err != nil {
		log.Fatal(err)
	}
	if selectors.Len() == 0 || network.Len() == 0 {
		log.Fatal("incomplete EasyList")
	}
	for name, b := range map[string]*bytes.Buffer{"easylist.txt": &network, "selectors.txt": &selectors} {
		if err := os.WriteFile(name, b.Bytes(), 0644); err != nil {
			log.Fatal(err)
		}
	}
}

func cosmetic(line string) bool {
	if strings.Contains(line, "##") || strings.Contains(line, "#@#") {
		return true
	}
	i := strings.LastIndexByte(line, '$')
	return strings.HasPrefix(line, "@@") && i >= 0 && strings.HasPrefix(line[i+1:], "generichide")
}
