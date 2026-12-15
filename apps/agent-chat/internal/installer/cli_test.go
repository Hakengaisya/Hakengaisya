package installer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClientRegistrationChecksLauncherAndIdentity(t *testing.T) {
	home := mockHome(t)
	root, err := InstallRoot()
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(root, programName())
	if err = writeAtomic(bin, []byte("fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"codex", "omp", "claude", "agy"} {
		t.Run(name, func(t *testing.T) {
			var result InstallResult
			var u updates
			if err := u.client(home, bin, name, &result); err != nil {
				t.Fatal(err)
			}
			if err := u.commit(); err != nil {
				t.Fatal(err)
			}
			if ok, paired := ClientRegistration(name); !ok || paired {
				t.Fatal("registration needs no personal key")
			}
			path, _ := credentialPath(name)
			if err := writeAtomic(path, []byte("invalid-key"), 0600); err != nil {
				t.Fatal(err)
			}
			if ok, paired := ClientRegistration(name); !ok || !paired {
				t.Fatal("discovery should check only key file metadata")
			}
			config, _, _ := clientFiles(home, name)
			data, err := os.ReadFile(config)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(config, []byte("malformed"), 0600); err != nil {
				t.Fatal(err)
			}
			if ok, _ := ClientRegistration(name); ok {
				t.Fatal("malformed config accepted")
			}
			if err := os.WriteFile(config, data, 0600); err != nil {
				t.Fatal(err)
			}
			var other updates
			if err := other.client(home, filepath.Join(home, "wrong"), name, &result); err != nil {
				t.Fatal(err)
			}
			if err := other.commit(); err != nil {
				t.Fatal(err)
			}
			if ok, _ := ClientRegistration(name); ok {
				t.Fatal("wrong launcher accepted")
			}
		})
	}
}
