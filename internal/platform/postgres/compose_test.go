package postgres

import (
	"net/url"
	"strings"
	"testing"
)

func TestComposeDatabaseURL(t *testing.T) {
	config := []byte(`{"services":{"postgres":{
		"environment":{"POSTGRES_USER":"test-user","POSTGRES_PASSWORD":"#test:@%+","POSTGRES_DB":"qiong_dev"},
		"ports":[{"host_ip":"127.0.0.1","target":5432,"published":"55439","protocol":"tcp"}]
	}}}`)
	for override, want := range map[string]string{"": "/qiong_dev", "postgres": "/postgres"} {
		connection, err := composeDatabaseURL(config, override)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := url.Parse(connection)
		if err != nil {
			t.Fatal("configured database URL could not be parsed")
		}
		password, _ := parsed.User.Password()
		if parsed.Host != "127.0.0.1:55439" || parsed.Path != want ||
			parsed.User.Username() != "test-user" || password != "#test:@%+" {
			t.Fatal("expected the published port, selected database and escaped local credentials")
		}
	}

	nonLocal := []byte(strings.ReplaceAll(string(config), "127.0.0.1", "0.0.0.0"))
	if _, err := composeDatabaseURL(nonLocal, ""); err == nil {
		t.Fatal("expected non-loopback port to be rejected")
	}
}
