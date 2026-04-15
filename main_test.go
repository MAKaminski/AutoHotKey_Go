//go:build windows

package main

import "testing"

func TestSanitizePhone(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"(555) 123-4567", "5551234567"},
		{"555.123.4567", "5551234567"},
		{"+1-555-123-4567", "15551234567"},
		{"5551234567", "5551234567"},
		{"abc", ""},
		{"", ""},
	}
	for _, tt := range tests {
		got := sanitizePhone(tt.input)
		if got != tt.want {
			t.Errorf("sanitizePhone(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestValidateConfig(t *testing.T) {
	saved := conf
	defer func() { conf = saved }()

	conf = Config{}
	if err := validateConfig(); err == nil {
		t.Error("expected error when lookup_exe is empty")
	}

	conf = Config{LookupExe: "lookup.exe"}
	if err := validateConfig(); err == nil {
		t.Error("expected error when dialed_log_path is empty")
	}

	conf = Config{LookupExe: "lookup.exe", DialedLogPath: "logs/dialed"}
	if err := validateConfig(); err == nil {
		t.Error("expected error when systems is empty")
	}

	conf = Config{
		LookupExe:     "lookup.exe",
		DialedLogPath: "logs/dialed",
		Systems:       []SystemConfig{{Name: "Web CRM", ScrapeMode: "web"}},
	}
	if err := validateConfig(); err == nil {
		t.Error("expected error when locations is empty")
	}

	conf = Config{
		LookupExe:     "lookup.exe",
		DialedLogPath: "logs/dialed",
		Systems:       []SystemConfig{{Name: "Web CRM", ScrapeMode: "web"}},
		Locations:     []OfficeLocation{{Name: "Local", HourOffset: 0}},
	}
	if err := validateConfig(); err != nil {
		t.Errorf("unexpected error for valid config: %v", err)
	}
}

func TestIsSafeToCall_UnknownTimezone(t *testing.T) {
	saved := conf
	savedLoc := vLocation
	defer func() {
		conf = saved
		vLocation = savedLoc
	}()

	conf = Config{
		Locations:     []OfficeLocation{{Name: "Local", HourOffset: 0}},
		TZCallWindows: map[string]TZCallWindow{"ET": {Start: 8, End: 21}},
	}
	vLocation = "Local"

	ok, msg := isSafeToCall("UNKNOWN_TZ")
	if ok {
		t.Error("expected false for unknown timezone code")
	}
	if msg == "" {
		t.Error("expected non-empty reason for unknown timezone code")
	}
}

func TestIsSafeToCall_KnownTimezone_NoPanic(t *testing.T) {
	saved := conf
	savedLoc := vLocation
	defer func() {
		conf = saved
		vLocation = savedLoc
	}()

	conf = Config{
		Locations:     []OfficeLocation{{Name: "Local", HourOffset: 0}},
		TZCallWindows: map[string]TZCallWindow{"ET": {Start: 8, End: 21}},
	}
	vLocation = "Local"

	// Result depends on current time; just verify no panic and correct return types.
	ok, reason := isSafeToCall("ET")
	if !ok && reason == "" {
		t.Error("blocked call must include a reason")
	}
}
