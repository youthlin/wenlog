package timezone

import "testing"

func TestTimezoneValidationAndFallback(t *testing.T) {
	for _, value := range []string{"UTC", "Asia/Shanghai", "America/New_York", ""} {
		if _, err := Parse(value); err != nil {
			t.Fatalf("%s: %v", value, err)
		}
	}
	for _, value := range []string{"Local", "invalid/timezone", "../etc/passwd"} {
		if _, err := Parse(value); err == nil {
			t.Fatalf("accepted %s", value)
		}
	}
	if Location("invalid/timezone").String() != Default {
		t.Fatal("invalid persisted setting should use the default")
	}
}
