//go:build darwin

package machineid

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cronPath is the PATH that cron gives its jobs. It lacks /usr/sbin, where
// the macOS tools live.
const cronPath = "/usr/bin:/bin"

// writeFakeTool creates an executable called name in dir that prints output.
func writeFakeTool(t *testing.T, dir, name, output string) {
	t.Helper()

	script := "#!/bin/sh\necho '" + output + "'\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

// TestDefaultExecutorRunsToolsWithCronPath tests that every macOS tool the
// collectors use runs when PATH does not include /usr/sbin.
func TestDefaultExecutorRunsToolsWithCronPath(t *testing.T) {
	t.Setenv("PATH", cronPath)

	tests := []struct {
		name string
		args []string
	}{
		{"system_profiler", []string{"SPHardwareDataType", "-json"}},
		{"ioreg", []string{"-d2", "-c", "IOPlatformExpertDevice"}},
		{"sysctl", []string{"-n", "kern.ostype"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			executor := &defaultCommandExecutor{}
			output, err := executor.Execute(context.Background(), tt.name, tt.args...)
			if err != nil {
				t.Fatalf("Execute(%q) with PATH=%s: %v", tt.name, cronPath, err)
			}
			if output == "" {
				t.Errorf("Execute(%q) returned no output", tt.name)
			}
		})
	}
}

// TestIDDoesNotDependOnPath tests that the ID is the same with and without
// /usr/sbin in PATH. MAC addresses are included because they need no command:
// they used to hide the failure of every other component behind a different ID.
func TestIDDoesNotDependOnPath(t *testing.T) {
	generate := func(path string) (string, []string) {
		t.Setenv("PATH", path)

		p := New().WithCPU().WithSystemUUID().WithMotherboard().WithMAC()
		id, err := p.ID(context.Background())
		if err != nil {
			t.Fatalf("ID() with PATH=%s: %v", path, err)
		}

		return id, p.Diagnostics().Collected
	}

	wantID, wantCollected := generate(cronPath + ":/usr/sbin:/sbin")
	gotID, gotCollected := generate(cronPath)

	// The IDs identify the machine running the tests, so they are not printed.
	if gotID != wantID {
		t.Errorf("ID differs without /usr/sbin in PATH: collected %v, want %v", gotCollected, wantCollected)
	}
}

// TestDefaultExecutorIgnoresToolsInPath tests that a program with the name of
// a macOS tool placed earlier in PATH cannot supply the hardware values.
func TestDefaultExecutorIgnoresToolsInPath(t *testing.T) {
	dir := t.TempDir()
	writeFakeTool(t, dir, "sysctl", "planted")
	t.Setenv("PATH", dir+":/usr/sbin:"+cronPath)

	executor := &defaultCommandExecutor{}
	output, err := executor.Execute(context.Background(), "sysctl", "-n", "kern.ostype")
	if err != nil {
		t.Fatal(err)
	}
	if output != "Darwin" {
		t.Errorf("Execute returned %q, want the output of the system tool", output)
	}
}

// TestDefaultExecutorFallsBackToPath tests that a tool missing from the
// system directory is still looked up in PATH.
func TestDefaultExecutorFallsBackToPath(t *testing.T) {
	original := macOSToolDir
	t.Cleanup(func() { macOSToolDir = original })
	macOSToolDir = t.TempDir()

	dir := t.TempDir()
	writeFakeTool(t, dir, "sysctl", "from PATH")
	t.Setenv("PATH", dir+":"+cronPath)

	executor := &defaultCommandExecutor{}
	output, err := executor.Execute(context.Background(), "sysctl", "-n", "kern.ostype")
	if err != nil {
		t.Fatal(err)
	}
	if output != "from PATH" {
		t.Errorf("Execute returned %q, want the output of the tool in PATH", output)
	}
}

// TestCommandErrorKeepsBareToolName tests that a failure of a tool run by its
// full path is still reported under the short command name.
func TestCommandErrorKeepsBareToolName(t *testing.T) {
	executor := &defaultCommandExecutor{}
	_, err := executor.Execute(context.Background(), "sysctl", "-n", "machineid.no.such.name")

	cmdErr, ok := errors.AsType[*CommandError](err)
	if !ok {
		t.Fatalf("Expected CommandError, got %T: %v", err, err)
	}
	if cmdErr.Command != "sysctl" {
		t.Errorf("Command = %q, want %q", cmdErr.Command, "sysctl")
	}
	if !strings.HasPrefix(cmdErr.Error(), `command "sysctl" failed: `) {
		t.Errorf("Error() = %q, want it to start with the short command name", cmdErr.Error())
	}
}
