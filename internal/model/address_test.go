package model

import "testing"

func TestCleanHost(t *testing.T) {
	for _, s := range []string{"192.0.2.10", "fd00::5", "fe80::1%eth0", "fe80::1%br-lan.12", "jump.example.net", "db_01", "서버실-1"} {
		if !CleanHost(s) {
			t.Errorf("%q is refused", s)
		}
	}
	for _, s := range []string{"", "-oProxyCommand", "a b", "a\nb", "fe80::1%eth0\nMatch exec x", "fe80::1% ", "fe80::1%a,b", "host;id", "$(id)", "a/b"} {
		if CleanHost(s) {
			t.Errorf("%q is taken", s)
		}
	}
	for _, s := range []string{"jump.example.net", "fe80::1%a\rb", ""} {
		if CleanIP(s) {
			t.Errorf("%q is taken for an address", s)
		}
	}
}
