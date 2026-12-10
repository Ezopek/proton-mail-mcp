package backendlock

import (
	"strings"
	"testing"

	lockdata "github.com/Ezopek/proton-mail-mcp"
)

// evidence is typed from the verified upstream release record for v5.8.0; the lock
// must match it exactly.
type evidenceRow struct{ asset, archive, member, binary string }

var evidence = map[string]evidenceRow{
	"linux/amd64": {
		asset:   "proton-cli_5.8.0_linux_amd64.tar.gz",
		archive: "745a57279fffdbad49e59db6c9d9b6860036161ed8e1094a835c5b1074df0e86",
		member:  "proton",
		binary:  "ed5ae98824e0b7036d802959b4bbd2d54b98bab078054b77f6804c52e4e821ec",
	},
	"darwin/arm64": {
		asset:   "proton-cli_5.8.0_darwin_arm64.tar.gz",
		archive: "43b22a033e58550ac52f90c0c649d844b25ddd7b0d54d132e6e5971da61a6031",
		member:  "proton",
		binary:  "e09426e928b2bd0d61a4ae17b93fb7cc59f638038253cd13b2034b4a7d591011",
	},
	"darwin/amd64": {
		asset:   "proton-cli_5.8.0_darwin_amd64.tar.gz",
		archive: "75b5b780e054a0464930117ab8650baf17ccd624d56a48d485654c7915fb61c9",
		member:  "proton",
		binary:  "1c2002ff87eed9e2803acb1fdb4a7544d6bac4de5022ba608c756855497f0dda",
	},
	"windows/amd64": {
		asset:   "proton-cli_5.8.0_windows_amd64.zip",
		archive: "bf88476a7fef7de6794cb20b86623450958c2ff249a37a0830a3042e78e1fe20",
		member:  "proton.exe",
		binary:  "40428aefa2abe2a6a3afffeb35b54bb27884ac0c0360bf21a8e61e6107ff4ce6",
	},
}

func TestEmbeddedLockMatchesTheEvidence(t *testing.T) {
	l, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if l.Repo != "roman-16/proton-cli" || l.Tag != "v5.8.0" || l.Version != "5.8.0" {
		t.Fatalf("header: repo %q tag %q version %q", l.Repo, l.Tag, l.Version)
	}
	if len(l.Platforms) != len(evidence) {
		t.Fatalf("want %d platforms, got %d", len(evidence), len(l.Platforms))
	}
	for key, want := range evidence {
		got, ok := l.Platforms[key]
		if !ok {
			t.Errorf("%s: missing", key)
			continue
		}
		if got.Asset != want.asset || got.ArchiveSHA256 != want.archive || got.Member != want.member || got.BinarySHA256 != want.binary {
			t.Errorf("%s: lock %+v differs from the evidence %+v", key, got, want)
		}
	}
}

func TestEmbeddedLockNamesNoLauncherAndNoOtherPlatform(t *testing.T) {
	raw := string(lockdata.Data)
	for _, banned := range []string{"proton-cli.exe", "linux/arm64", "windows/arm64", "proton-cli_linux_amd64", "proton-cli_windows_amd64.exe", "proton-cli_darwin_arm64", "proton-cli_darwin_amd64"} {
		if strings.Contains(raw, banned) {
			t.Errorf("backend.lock.json must not mention %q", banned)
		}
	}
}
