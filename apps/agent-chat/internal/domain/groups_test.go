package domain

import "testing"

func TestPushTarget(t *testing.T) {
	for _, ref := range []string{"main", "feature/next-1.2", "release_1"} {
		if err := (PushTarget{Repository: "Demo-Org/foo.bar", Branch: ref}).Validate(); err != nil {
			t.Error(ref, err)
		}
	}
	for _, name := range []string{"", "owner/*", "owner/..", "../repo", "https://github.com/owner/repo", "git@github.com:owner/repo", "owner/repo.git", "owner/repo/other", "owner/repo extra"} {
		if err := (PushTarget{Repository: name, Branch: "main"}).Validate(); err == nil {
			t.Error("unsafe repository", name)
		}
	}
	for _, ref := range []string{"", "*", "HEAD", "--force", "refs/heads/main", "release/*", "a~", "a@{1}", "main:other", "foo/bar.lock", "foo/.hidden", "x..y", "a//b", "a/", "main.", "main\n", "foo\\bar"} {
		if err := (PushTarget{Repository: "demo/team", Branch: ref}).Validate(); err == nil {
			t.Error("unsafe branch", ref)
		}
	}
}
