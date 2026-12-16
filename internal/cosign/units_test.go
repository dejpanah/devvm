package cosign

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The timers start a run and a releases-only run, each hourly: the
// first stays active while a base builds, so the second publishes
// releases then; install.sh installs both.
func TestTimers(t *testing.T) {
	for file, unit := range map[string]string{"devvm-cosign.timer": "devvm-cosign@run.service", "devvm-cosign-releases.timer": "devvm-cosign@releases.service"} {
		if got := unitValues(t, file, "Timer", "Unit"); !slices.Equal(got, []string{unit}) || unitValues(t, file, "Timer", "OnCalendar") == nil {
			t.Errorf("%s doesn't start %s on a calendar", file, unit)
		}
	}
	if !slices.Contains(installedUnits(t), "devvm-cosign-releases.timer") {
		t.Error("install.sh doesn't install the releases timer")
	}
}

// The podman service starts with nothing of the last run's: the user's
// podman files in /dev/shm, which no folder it empties holds and which
// outlive it, its lock's among them, go first, before podman reads them.
func TestPodmanUnitStartsClean(t *testing.T) {
	pre := unitValues(t, "devvm-cosign-podman.service", "Service", "ExecStartPre")
	want := "/usr/bin/find /dev/shm -maxdepth 1 -user devvm-cosign -name libpod* -delete"
	if len(pre) == 0 || pre[0] != want {
		t.Errorf("the podman unit's first ExecStartPre is %q, want %q", pre, want)
	}
}

// The podman service puts each container's cgroup below its own, which
// systemd delegates to the co-signer's user: crun's default, beside it in
// its slice, fails every container with release.sh's limits. Its config
// is the one install.sh installs, root's and no one else's to write,
// outside the build folder, the only one the service may write.
func TestPodmanUnitSplitsCgroups(t *testing.T) {
	const unit, conf = "devvm-cosign-podman.service", "/usr/local/share/devvm-cosign/containers.conf"
	if env := unitValues(t, unit, "Service", "Environment"); !slices.Contains(env, "CONTAINERS_CONF_OVERRIDE="+conf) {
		t.Errorf("the podman unit's Environment is %q, with no CONTAINERS_CONF_OVERRIDE=%s", env, conf)
	}
	for file, want := range map[string]string{
		"install.sh": "\ninstall -d -m 0755 -o root -g root /usr/local/share/devvm-cosign\n" +
			`install -m 0644 -o root -g root "$here/containers.conf" ` + conf + "\n",
		"containers.conf": "\n[containers]\ncgroups = \"split\"\n",
	} {
		if !strings.Contains(readRepo(t, "packaging/cosign/"+file), want) {
			t.Errorf("%s has no %q", file, want)
		}
	}
	if rw, want := unitValues(t, unit, "Service", "ReadWritePaths"), []string{"/var/lib/devvm-cosign-build"}; !slices.Equal(rw, want) {
		t.Errorf("the podman unit's ReadWritePaths are %q, want %q", rw, want)
	}
}

// The runs, their base builds' QEMU and the podman service's containers
// share one memory limit, devvm-cosign.slice's 90% with no swap, so a
// release built while a base builds can't push the machine into the
// out-of-memory killer. Within it, the containers get room for a
// release's container beside a base's key container, with a GiB for
// podman, conmon and pasta, and the podman service's processes go first:
// at 1000, each outscores every process at 0, QEMU's whatever its size,
// as a process's score adds its oom_score_adj times the limit / 1000.
func TestUnitsShareOneMemoryLimit(t *testing.T) {
	for _, s := range []struct{ file, section, key, want string }{
		{"devvm-cosign.slice", "Slice", "MemoryMax", "90%"},
		{"devvm-cosign.slice", "Slice", "MemorySwapMax", "0"},
		{"devvm-cosign@.service", "Service", "Slice", "devvm-cosign.slice"},
		{"devvm-cosign-podman.service", "Service", "Slice", "devvm-cosign.slice"},
		{"devvm-cosign-podman.service", "Service", "MemorySwapMax", "0"},
		{"devvm-cosign-podman.service", "Service", "OOMScoreAdjust", "1000"},
	} {
		if got := unitValues(t, s.file, s.section, s.key); !slices.Equal(got, []string{s.want}) {
			t.Errorf("%s's [%s] %s is %q, want %q", s.file, s.section, s.key, got, s.want)
		}
	}
	if !slices.Contains(installedUnits(t), "devvm-cosign.slice") {
		t.Error("install.sh doesn't install devvm-cosign.slice")
	}
	release := gib(t, "release.sh's container", regexp.MustCompile(`--memory (\d+)g\b`), readRepo(t, "scripts/release.sh"))
	key := gib(t, "the key container", regexp.MustCompile(`"--memory", "(\d+)g"`), readRepo(t, "internal/cosign/vm.go"))
	want := strconv.Itoa(release+key+1) + "G"
	if got := unitValues(t, "devvm-cosign-podman.service", "Service", "MemoryMax"); !slices.Equal(got, []string{want}) {
		t.Errorf("the podman unit's MemoryMax is %q, want %s: release.sh's %d GiB container beside the key's %d GiB, and a GiB for podman", got, want, release, key)
	}
}

// unitValues reads packaging/cosign's unit file and returns each value
// of key in [section], in order.
func unitValues(t *testing.T, file, section, key string) []string {
	t.Helper()
	var values []string
	in := ""
	for line := range strings.SplitSeq(readRepo(t, "packaging/cosign/"+file), "\n") {
		if name, ok := strings.CutPrefix(line, "["); ok {
			in = strings.TrimSuffix(name, "]")
		} else if k, v, ok := strings.Cut(line, "="); ok && in == section && k == key {
			values = append(values, v)
		}
	}
	return values
}

// installedUnits is the list of units install.sh's loop installs.
func installedUnits(t *testing.T) []string {
	t.Helper()
	for line := range strings.SplitSeq(readRepo(t, "packaging/cosign/install.sh"), "\n") {
		if units, ok := strings.CutPrefix(line, "for u in "); ok {
			units, _, _ = strings.Cut(units, ";")
			return strings.Fields(units)
		}
	}
	t.Fatal("install.sh has no loop over its units")
	return nil
}

// readRepo reads a file of the repo's, by its path from the root.
func readRepo(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile("../../" + path) //nolint:gosec // the repo's own files
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// gib finds the one memory limit re matches in text, in GiB.
func gib(t *testing.T, what string, re *regexp.Regexp, text string) int {
	t.Helper()
	m := re.FindAllStringSubmatch(text, -1)
	if len(m) != 1 {
		t.Fatalf("%s's memory limit: %d matches of %s, want 1", what, len(m), re)
	}
	n, err := strconv.Atoi(m[0][1])
	if err != nil {
		t.Fatal(err)
	}
	return n
}
