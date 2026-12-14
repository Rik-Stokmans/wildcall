package main

import "testing"

func TestServerEnv(t *testing.T) {
	get := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{nil, ":47800"},
		{map[string]string{"WILDCALL_SERVER_BIND": "127.0.0.1", "WILDCALL_SERVER_PORT": "47900"}, "127.0.0.1:47900"},
		{map[string]string{"WILDCALL_SERVER_BIND": "127.0.0.1"}, "127.0.0.1:47800"},
		{map[string]string{"WILDCALL_SERVER_BIND": "::1"}, "[::1]:47800"},
		{map[string]string{"WILDCALL_SERVER_LISTEN": "0.0.0.0:1", "WILDCALL_SERVER_PORT": "2"}, "0.0.0.0:1"},
	} {
		if got := serverEnv(get(c.env)).listen; got != c.want {
			t.Errorf("%v: listen %q, want %q", c.env, got, c.want)
		}
	}
	if e := serverEnv(get(map[string]string{"WILDCALL_SERVER_MAX_PLAYERS": "5", "WILDCALL_LOG_FORMAT": "json"})); e.maxPlayers != 5 || e.logFormat != "json" {
		t.Errorf("%+v", e)
	}
}
