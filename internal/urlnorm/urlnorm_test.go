package urlnorm

import "testing"

func TestParse(t *testing.T) {
	cases := []struct {
		raw   string
		proto Proto
		auth  string
		host  string
		slug  string
	}{
		{"https://github.com/eryajf/dbx.git", ProtoHTTPS, "github.com", "github.com", "eryajf/dbx"},
		{"https://github.com/eryajf/dbx/", ProtoHTTPS, "github.com", "github.com", "eryajf/dbx"},
		{"https://user@github.com/eryajf/dbx.git", ProtoHTTPS, "user@github.com", "github.com", "eryajf/dbx"},
		{"http://git.corp.local:8080/team/proj.git", ProtoHTTP, "git.corp.local:8080", "git.corp.local", "team/proj"},
		{"git@github.com:eryajf/dbx.git", ProtoSSH, "git@github.com", "github.com", "eryajf/dbx"},
		{"github-personal:eryajf/dbx.git", ProtoSSH, "github-personal", "github-personal", "eryajf/dbx"},
		{"ssh://git@gitlab.corp.com:2222/group/sub/proj.git", ProtoSSHURL, "git@gitlab.corp.com:2222", "gitlab.corp.com", "group/sub/proj"},
		{"file:///tmp/repo.git", ProtoLocal, "", "", "/tmp/repo.git"},
		{`C:\Users\dev\repo`, ProtoLocal, "", "", `C:\Users\dev\repo`},
		{"/tmp/upstream.git", ProtoLocal, "", "", "/tmp/upstream.git"},
	}

	for _, tc := range cases {
		got := Parse(tc.raw)
		if got.Proto != tc.proto || got.Auth != tc.auth || got.Host != tc.host || got.Slug != tc.slug {
			t.Errorf("Parse(%q) = %+v, want proto=%q auth=%q host=%q slug=%q",
				tc.raw, got, tc.proto, tc.auth, tc.host, tc.slug)
		}
	}
}

func TestBuildFromSlug(t *testing.T) {
	cases := []struct {
		slug string
		tpl  string
		want string
	}{
		{"t8y2/dbx", "git@github.com:eryajf/dbx.git", "git@github.com:t8y2/dbx.git"},
		{"t8y2/dbx/", "https://github.com/eryajf/dbx.git", "https://github.com/t8y2/dbx.git"},
		{"team/proj.git", "ssh://git@gitlab.corp.com:2222/me/proj.git", "ssh://git@gitlab.corp.com:2222/team/proj.git"},
		{"t8y2/dbx", "github-work:me/dbx.git", "github-work:t8y2/dbx.git"},
		{"t8y2/dbx", "/tmp/local.git", "https://github.com/t8y2/dbx.git"},
	}

	for _, tc := range cases {
		if got := BuildFromSlug(tc.slug, tc.tpl); got != tc.want {
			t.Errorf("BuildFromSlug(%q, %q) = %q, want %q", tc.slug, tc.tpl, got, tc.want)
		}
	}
}

func TestNormalizeRepoID(t *testing.T) {
	a := NormalizeRepoID("git@github.com:Eryajf/DBX.git")
	b := NormalizeRepoID("https://github.com/eryajf/dbx/")
	c := NormalizeRepoID("ssh://git@github.com/eryajf/dbx.git")
	if a != b || b != c {
		t.Fatalf("expected same normalized ID across protocols/case: %q vs %q vs %q", a, b, c)
	}
	if a != "github.com/eryajf/dbx" {
		t.Fatalf("unexpected ID: %q", a)
	}
}

func TestRepoNameFromSlug(t *testing.T) {
	if got := RepoNameFromSlug("group/sub/my-repo.git"); got != "my-repo" {
		t.Fatalf("got %q, want my-repo", got)
	}
}
