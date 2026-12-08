package runtime

import "testing"

func TestValidateCreateRequest(t *testing.T) {
	valid := CreateRequest{Name:"web-app", Image:"nginx:alpine", CPUCores:1, MemoryMB:256, Ports:[]string{"80:8080/tcp"}, Environment:map[string]string{"APP_MODE":"production"}}
	if err := Validate(valid); err != nil { t.Fatalf("valid request rejected: %v", err) }
}

func TestValidateRejectsUnsafeOrInvalidSettings(t *testing.T) {
	cases := []CreateRequest{
		{Name:"bad name", Image:"nginx", CPUCores:1, MemoryMB:256},
		{Name:"ok-name", Image:"../host", CPUCores:1, MemoryMB:256},
		{Name:"ok-name", Image:"nginx", CPUCores:0, MemoryMB:256},
		{Name:"ok-name", Image:"nginx", CPUCores:1, MemoryMB:32},
		{Name:"ok-name", Image:"nginx", CPUCores:1, MemoryMB:256, Ports:[]string{"8080:80"}},
		{Name:"ok-name", Image:"nginx", CPUCores:1, MemoryMB:256, Environment:map[string]string{"BAD KEY":"x"}},
	}
	for i, input := range cases { if err := Validate(input); err == nil { t.Errorf("case %d should be rejected", i) } }
}
