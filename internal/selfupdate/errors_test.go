package selfupdate

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestErrorMessages checks that every typed failure renders a message naming
// its inputs and a remedy that says what to do next.
func TestErrorMessages(t *testing.T) {
	at := time.Date(2026, 12, 19, 15, 4, 0, 0, time.UTC)
	kitchen := at.Local().Format(time.Kitchen)
	cause := errors.New("dial tcp: i/o timeout")

	tests := []struct {
		err        Error
		name       string
		wantError  []string
		wantRemedy []string
	}{
		{
			name:       "not comparable",
			err:        &NotComparableError{Version: "devel"},
			wantError:  []string{`"devel"`, "not a release version"},
			wantRemedy: []string{ToolName + " update -version"},
		},
		{
			name:       "unsupported platform",
			err:        &UnsupportedPlatformError{GOOS: "plan9", GOARCH: "386"},
			wantError:  []string{"plan9/386"},
			wantRemedy: []string{"-method go"},
		},
		{
			name:       "missing tool",
			err:        &MissingToolError{Tool: "cosign", Purpose: "verify signatures", Install: "brew install cosign"},
			wantError:  []string{"cosign is not installed", "verify signatures"},
			wantRemedy: []string{"brew install cosign"},
		},
		{
			name:       "no connectivity",
			err:        &NoConnectivityError{Err: cause, URL: "https://api.github.com"},
			wantError:  []string{"https://api.github.com", cause.Error()},
			wantRemedy: []string{"network connection"},
		},
		{
			name:       "rate limited",
			err:        &RateLimitedError{RetryAt: at, Status: 429},
			wantError:  []string{"HTTP 429", kitchen},
			wantRemedy: []string{"Wait until " + kitchen, "-check"},
		},
		{
			name:       "budget exhausted",
			err:        &BudgetExhaustedError{NextAt: at, Limit: 5, Window: time.Hour},
			wantError:  []string{"limit of 5", "1h0m0s", kitchen},
			wantRemedy: []string{kitchen, EnvBudget},
		},
		{
			name:       "release not found",
			err:        &ReleaseNotFoundError{Tag: "v9.9.9"},
			wantError:  []string{`"v9.9.9"`, Repository},
			wantRemedy: []string{Repository + "/releases"},
		},
		{
			name:       "asset not found",
			err:        &AssetNotFoundError{Asset: "machineid_linux_amd64.tar.gz", Tag: "v0.2.1"},
			wantError:  []string{"v0.2.1", "machineid_linux_amd64.tar.gz"},
			wantRemedy: []string{"-version", "-method go"},
		},
		{
			name: "checksum mismatch",
			err: &ChecksumMismatchError{
				Asset:    "machineid.zip",
				Expected: "0123456789abcdef0123",
				Actual:   "fedcba9876543210fedc",
			},
			wantError:  []string{"machineid.zip", "0123456789ab…", "fedcba987654…", "nothing was installed"},
			wantRemedy: []string{Repository + "/issues"},
		},
		{
			name:       "signature cosign",
			err:        &SignatureError{Asset: "machineid.tar.gz", Tool: "cosign", Detail: "not installed"},
			wantError:  []string{"machineid.tar.gz", "cosign", "not installed"},
			wantRemedy: []string{"Install cosign", "-require-signature"},
		},
		{
			name:       "signature other tool",
			err:        &SignatureError{Asset: "machineid.pkg", Tool: "pkgutil", Detail: "bad signature"},
			wantError:  []string{"machineid.pkg", "pkgutil", "bad signature"},
			wantRemedy: []string{"Do not install", Repository + "/issues"},
		},
		{
			name:       "needs root",
			err:        &NeedsRootError{Reason: "installer(8) writes /usr/local", Command: "machineid update -yes"},
			wantError:  []string{"root privileges are required", "installer(8)"},
			wantRemedy: []string{"sudo machineid update -yes"},
		},
		{
			name:       "not writable",
			err:        &NotWritableError{Err: cause, Dir: "/usr/local/bin"},
			wantError:  []string{"/usr/local/bin is not writable", cause.Error()},
			wantRemedy: []string{"/usr/local/bin", "sudo " + ToolName},
		},
		{
			name: "wrong location with alternative",
			err: &WrongInstallLocationError{
				Running:     "/opt/bin/machineid",
				Destination: "/home/u/go/bin/machineid",
				Alternative: "-method release",
			},
			wantError:  []string{"/home/u/go/bin/machineid", "/opt/bin/machineid"},
			wantRemedy: []string{"-method release", "-force"},
		},
		{
			name:       "wrong location without alternative",
			err:        &WrongInstallLocationError{Running: "/opt/bin/machineid", Destination: "/home/u/go/bin/machineid"},
			wantError:  []string{"/home/u/go/bin/machineid", "/opt/bin/machineid"},
			wantRemedy: []string{"Nothing installs to /opt/bin/machineid", "-force"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := tt.err.Error()
			for _, want := range tt.wantError {
				if !strings.Contains(msg, want) {
					t.Errorf("Error() = %q; want it to contain %q", msg, want)
				}
			}

			remedy := tt.err.Remedy()
			for _, want := range tt.wantRemedy {
				if !strings.Contains(remedy, want) {
					t.Errorf("Remedy() = %q; want it to contain %q", remedy, want)
				}
			}

			wrapped := fmt.Errorf("update failed: %w", tt.err)
			if got := RemedyOf(wrapped); got != remedy {
				t.Errorf("RemedyOf(wrapped) = %q; want %q", got, remedy)
			}
		})
	}
}

func TestRemedyOfPlainError(t *testing.T) {
	if got := RemedyOf(errors.New("plain")); got != "" {
		t.Errorf("RemedyOf(plain) = %q; want empty", got)
	}

	if got := RemedyOf(nil); got != "" {
		t.Errorf("RemedyOf(nil) = %q; want empty", got)
	}
}

func TestErrorUnwrap(t *testing.T) {
	cause := errors.New("permission denied")

	tests := []struct {
		err  error
		name string
	}{
		{name: "prerequisite", err: &PrerequisiteError{Err: cause}},
		{name: "no connectivity", err: &NoConnectivityError{Err: cause, URL: "https://github.com"}},
		{name: "not writable", err: &NotWritableError{Err: cause, Dir: "/usr/local/bin"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !errors.Is(tt.err, cause) {
				t.Errorf("errors.Is(%T, cause) = false; want true", tt.err)
			}
		})
	}
}

func TestPrerequisiteError(t *testing.T) {
	inner := &MissingToolError{Tool: "go", Purpose: "build from source", Install: "Install Go from https://go.dev/dl/"}
	err := fmt.Errorf("check: %w", &PrerequisiteError{Err: inner})

	if !IsPrerequisite(err) {
		t.Error("IsPrerequisite(wrapped prerequisite) = false; want true")
	}

	if IsPrerequisite(inner) {
		t.Error("IsPrerequisite(bare tool error) = true; want false")
	}

	if got, want := (&PrerequisiteError{Err: inner}).Error(), inner.Error(); got != want {
		t.Errorf("PrerequisiteError.Error() = %q; want %q", got, want)
	}

	if got, want := RemedyOf(err), inner.Install; got != want {
		t.Errorf("RemedyOf(prerequisite) = %q; want the inner remedy %q", got, want)
	}
}

func TestPrefix(t *testing.T) {
	tests := []struct {
		s    string
		want string
		n    int
	}{
		{s: "abcdef", n: 3, want: "abc"},
		{s: "abc", n: 3, want: "abc"},
		{s: "ab", n: 3, want: "ab"},
		{s: "", n: 3, want: ""},
	}

	for _, tt := range tests {
		if got := prefix(tt.s, tt.n); got != tt.want {
			t.Errorf("prefix(%q, %d) = %q; want %q", tt.s, tt.n, got, tt.want)
		}
	}
}

func TestFirstLine(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{in: "one\ntwo", want: "one"},
		{in: "\n\n  two  \nthree", want: "two"},
		{in: "   \n\t\n", want: ""},
		{in: "", want: ""},
	}

	for _, tt := range tests {
		if got := firstLine(tt.in); got != tt.want {
			t.Errorf("firstLine(%q) = %q; want %q", tt.in, got, tt.want)
		}
	}
}
