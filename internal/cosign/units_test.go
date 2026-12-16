package cosign

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// The timers start a run and a releases-only run, each hourly: the
// first stays active while a base builds, so the second publishes
// releases then; install.sh installs both.
func TestTimers(t *testing.T) {
	for file, unit := range map[string]string{"devvm-cosign.timer": "devvm-cosign@run.service", "devvm-cosign-releases.timer": "devvm-cosign@releases.service"} {
		data, err := os.ReadFile("../../packaging/cosign/" + file) //nolint:gosec // the repo's own unit
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "\nUnit="+unit+"\n") || !strings.Contains(string(data), "\nOnCalendar=") {
			t.Errorf("%s doesn't start %s on a calendar", file, unit)
		}
	}
	install, err := os.ReadFile("../../packaging/cosign/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(install), "devvm-cosign-releases.timer") {
		t.Error("install.sh doesn't install the releases timer")
	}
}

// The podman service starts with nothing of the last run's: the user's
// podman files in /dev/shm, which no folder it empties holds and which
// outlive it, its lock's among them, go first, before podman reads them.
func TestPodmanUnitStartsClean(t *testing.T) {
	data, err := os.ReadFile("../../packaging/cosign/devvm-cosign-podman.service")
	if err != nil {
		t.Fatal(err)
	}
	var pre []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if cmd, ok := strings.CutPrefix(line, "ExecStartPre="); ok {
			pre = append(pre, cmd)
		}
	}
	want := "/usr/bin/find /dev/shm -maxdepth 1 -user devvm-cosign -name libpod* -delete"
	if len(pre) == 0 || pre[0] != want {
		t.Errorf("the podman unit's first ExecStartPre is %q, want %q", pre, want)
	}
}

// The podman service puts each container's cgroup below its own, which
// systemd delegates to the co-signer's user: crun's default, beside it in
// system.slice, fails every container with release.sh's limits. Its
// config is the one install.sh installs, root's and no one else's to
// write, outside the build folder, the only one the service may write.
func TestPodmanUnitSplitsCgroups(t *testing.T) {
	const conf = "/usr/local/share/devvm-cosign/containers.conf"
	for file, want := range map[string]string{
		"devvm-cosign-podman.service": "\nEnvironment=CONTAINERS_CONF_OVERRIDE=" + conf + "\n",
		"install.sh": "\ninstall -d -m 0755 -o root -g root /usr/local/share/devvm-cosign\n" +
			`install -m 0644 -o root -g root "$here/containers.conf" ` + conf + "\n",
		"containers.conf": "\n[containers]\ncgroups = \"split\"\n",
	} {
		data, err := os.ReadFile("../../packaging/cosign/" + file) //nolint:gosec // the repo's own files
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), want) {
			t.Errorf("%s has no %q", file, want)
		}
	}
	unit, err := os.ReadFile("../../packaging/cosign/devvm-cosign-podman.service")
	if err != nil {
		t.Fatal(err)
	}
	var rw []string
	for line := range strings.SplitSeq(string(unit), "\n") {
		if paths, ok := strings.CutPrefix(line, "ReadWritePaths="); ok {
			rw = append(rw, paths)
		}
	}
	if want := []string{"/var/lib/devvm-cosign-build"}; !slices.Equal(rw, want) {
		t.Errorf("the podman unit's ReadWritePaths are %q, want %q", rw, want)
	}
}
