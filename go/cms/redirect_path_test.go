package cms

import "testing"

func TestRedirectPathIsOneSpelling(t *testing.T) {
	for in, want := range map[string]string{
		"/старий-плуг/": "старий-плуг", "%D1%81%D1%82": "ст", "%d1%81%D1%82": "ст", "a%2fb": "a%2Fb", "a%3Fb": "a%3Fb", "a%23b": "a%23b",
		"%5Cevil.example": "%5Cevil.example", "%2F%2Fevil.example": "%2F%2Fevil.example", "%FF%fe": "%FF%FE", "x%00y": "x%00y",
		"a b": "a%20b", "a%20b": "a%20b", "50%": "50%25", "50%25": "50%25", "%25D1%2581": "%25D1%2581", "%61bout": "about",
		"%D1": "%D1", "a+b": "a+b", "нов?q=%26": "нов?q=%26", "%zz": "%25zz", "": "",
	} {
		got := redirectPath(in)
		if got != want {
			t.Errorf("redirectPath(%q) = %q, want %q", in, got, want)
		}
		if again := redirectPath(got); again != got {
			t.Errorf("not stable: %q → %q", got, again)
		}
	}
}
