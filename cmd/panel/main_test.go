package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func isolateEnv(t *testing.T) {
	for _, k := range []string{"YK_API", "YK_PG_FILE", "YK_INSTALL_DIR", "YK_INSTALL_ORIGIN", "YK_INSTALL_ACCESS", "YK_ORIGINS", "YK_SCHEMA", "YK_OBJECT_ROOT", "YK_SECURE_COOKIES", "YK_CONFIG", "YK_POSTGRES", "YK_DEMO_UI", "YK_ROUTING", "YK_OBJECT_BACKEND", "YK_REDIS", "YK_COOKIE_PREFIX"} {
		t.Setenv(k, os.Getenv(k))
	}
}

func TestExplicitEmptyCookiePrefixSurvivesMigration(t *testing.T) {
	isolateEnv(t)
	t.Setenv("YK_COOKIE_PREFIX", "")
	if err := configure("https://example.invalid", "127.0.0.1:9110", filepath.Join(t.TempDir(), "data")); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("YK_COOKIE_PREFIX") != "" {
		t.Fatal("existing session cookie names were changed")
	}
}

func TestFileLimitNeverLowersSoftOrChangesHardLimit(t *testing.T) {
	var before, after syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &before); err != nil {
		t.Fatal(err)
	}
	actual, err := prepareFileLimit()
	if err != nil {
		t.Fatal(err)
	}
	if err = syscall.Getrlimit(syscall.RLIMIT_NOFILE, &after); err != nil {
		t.Fatal(err)
	}
	if after.Max != before.Max || after.Cur < before.Cur || actual != after.Cur || actual < min(before.Max, uint64(65535)) {
		t.Fatal("process limit changed unexpectedly")
	}
}

func TestStandaloneConfigurationHasOneListenerAndPrivateData(t *testing.T) {
	isolateEnv(t)
	data := filepath.Join(t.TempDir(), "data")
	if err := configure("https://example.invalid", "127.0.0.1:9110", data); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("YK_INSTALL_ACCESS") != "standalone" || os.Getenv("YK_PG_FILE") != filepath.Join(data, "database.json") || os.Getenv("YK_API") != "127.0.0.1:9110" {
		t.Fatal("wrong standalone settings")
	}
	for _, p := range []string{data, filepath.Join(data, "objects")} {
		s, e := os.Stat(p)
		if e != nil || s.Mode().Perm() != 0700 {
			t.Fatal("unsafe private directory")
		}
	}
}

func TestStandaloneRejectsPublicListenerOrNonHTTPSOrigin(t *testing.T) {
	isolateEnv(t)
	for _, c := range [][2]string{{"https://example.invalid", "0.0.0.0:9110"}, {"http://example.invalid", "127.0.0.1:9110"}, {"https://example.invalid/path", "127.0.0.1:9110"}} {
		if configure(c[0], c[1], filepath.Join(t.TempDir(), "data")) == nil {
			t.Fatal("accepted unsafe panel configuration")
		}
	}
}
