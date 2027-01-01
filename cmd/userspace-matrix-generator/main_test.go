/*
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 *
 * Copyright the KubeVirt Authors.
 */

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// An unrelated devel tree and an alternative CS10 build must never supply the
// versions reported for a default CS9 release. ARM firmware is a noarch RPM.
const buildFixture = `rpmtree(
    name = "libvirt-devel_x86_64_cs9",
    rpms = ["@libvirt-daemon-driver-qemu-0__99.0-1.el9.x86_64//rpm"],
)

rpmtree(
    name = "launcherbase_x86_64_cs10",
    rpms = [
        "@centos-stream-release-0__10.0-1.el10.x86_64//rpm",
        "@libvirt-daemon-driver-qemu-0__12.0-1.el10.x86_64//rpm",
        "@qemu-kvm-core-18__10.0-1.el10.x86_64//rpm",
    ],
)

rpmtree(
    name = "launcherbase_aarch64_cs9",
    rpms = [
        "@centos-stream-release-0__9.0-38.el9.aarch64//rpm",
        "@libvirt-daemon-driver-qemu-0__11.10.0-19.el9.aarch64//rpm",
        "@qemu-kvm-core-17__10.1.0-20.el9.aarch64//rpm",
        "@edk2-aarch64-0__20241117-8.el9.noarch//rpm",
    ],
)

rpmtree(
    name = "launcherbase_x86_64_cs9",
    rpms = [
        "@centos-stream-release-0__9.0-38.el9.x86_64//rpm",
        "@libvirt-daemon-driver-qemu-0__11.10.0-19.el9.x86_64//rpm",
        "@qemu-kvm-core-17__10.1.0-20.el9.x86_64//rpm",
        "@edk2-ovmf-0__20241117-8.el9.noarch//rpm",
        "@seabios-0__1.16.3-4.el9.x86_64//rpm",
        "@swtpm-0__0.8.0-2.el9.x86_64//rpm",
        "@passt-0__0__caret__20260611.ga9c61ff-1.el9.x86_64//rpm",
        "@virtiofsd-0__1.13.0__tilde__rc1__plus__git-1.el9.x86_64//rpm",
        # "@libvirt-daemon-driver-qemu-0__99.0-1.el9.x86_64//rpm",
    ],
)
`

const bazelrcFixture = "build --define=centos_stream_version=9\nbuild:cs10 --define=centos_stream_version=10\n"

func TestReleaseSnapshots(t *testing.T) {
	releases, err := parseReleases([]byte(`["v1.9.1", "v1.10.0", "v1.7.4"]`))
	if err != nil {
		t.Fatal(err)
	}
	var tags []string
	for _, r := range releases {
		tags = append(tags, r.tag)
	}
	if !slices.Equal(tags, []string{"v1.10.0", "v1.9.1", "v1.7.4"}) {
		t.Fatalf("releases sorted incorrectly: %v", tags)
	}
	for _, invalid := range []string{
		`[]`, `null`, `["v1.9"]`, `["release-1.9"]`, `["v1.9.0-rc"]`,
		`["v1.9.0-rc.x"]`, `["v1.9.0-preview.0"]`, `["v1.9.0-rc.0+build"]`,
		`["v1.10.0-rc.0", "v1.10.0"]`, `["v1.10.0-beta.0", "v1.10.0-rc.0"]`,
		`["v1.9.0", "v1.9.1"]`, `["v1.9.1", "v1.9.1"]`, `{"tag":"v1.9.1"}`,
	} {
		t.Run(invalid, func(t *testing.T) {
			if _, err := parseReleases([]byte(invalid)); err == nil {
				t.Fatal("accepted invalid release list")
			}
		})
	}
}

func TestPrereleaseSnapshots(t *testing.T) {
	for _, tag := range []string{"v1.10.0-alpha.0", "v1.10.0-beta.0", "v1.10.0-rc.0"} {
		t.Run(tag, func(t *testing.T) {
			releases, err := parseReleases([]byte(`["v1.9.1", "` + tag + `"]`))
			if err != nil {
				t.Fatal(err)
			}
			if len(releases) != 2 || releases[0].tag != tag || releases[1].tag != "v1.9.1" {
				t.Fatalf("releases sorted incorrectly: %+v", releases)
			}
		})
	}
}

func TestDefaultBuildAndArchitectureVersions(t *testing.T) {
	rows, err := parseRows(buildFixture, bazelrcFixture)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].arch != "x86_64" || rows[1].arch != "aarch64" {
		t.Fatalf("unexpected architecture rows: %+v", rows)
	}
	if rows[0].distro != "CentOS Stream 9" || rows[0].kernel != "CentOS Stream 9 / EL 9 distribution kernel" {
		t.Fatalf("incorrect base/kernel guidance: %+v", rows[0])
	}
	want := []string{
		"`0:11.10.0-19.el9`", "`17:10.1.0-20.el9`", "`0:20241117-8.el9`",
		"`0:1.16.3-4.el9`", "`0:0.8.0-2.el9`", "`0:0^20260611.ga9c61ff-1.el9`",
		"`0:1.13.0~rc1+git-1.el9`",
	}
	if !slices.Equal(rows[0].versions, want) {
		t.Fatalf("wrong RPM versions: got %v, want %v", rows[0].versions, want)
	}
	if rows[1].versions[2] != "`0:20241117-8.el9`" || rows[1].versions[3] != "N/A" {
		t.Fatalf("incorrect ARM firmware versions: %+v", rows[1])
	}

	cs10, err := parseRows(buildFixture, "build --define=centos_stream_version=10\n")
	if err != nil || len(cs10) != 1 || cs10[0].distro != "CentOS Stream 10" || cs10[0].versions[1] != "`18:10.0-1.el10`" {
		t.Fatalf("CS10 default selection: %+v, %v", cs10, err)
	}

	legacy := strings.ReplaceAll(buildFixture, "_cs9", "")
	rows, err = parseRows(legacy, "build --color=yes\n")
	if err != nil || len(rows) != 2 || rows[0].versions[0] != want[0] {
		t.Fatalf("legacy unsuffixed targets: %+v, %v", rows, err)
	}
}

func TestInvalidDependencyLayouts(t *testing.T) {
	for _, tc := range []struct{ name, build, rc, message string }{
		{"unknown default", buildFixture, "build --define=centos_stream_version=11\n", "no launcherbase"},
		{"missing default", buildFixture, "", "no launcherbase"},
		{"duplicate default", buildFixture, bazelrcFixture + bazelrcFixture, "multiple default"},
		{"duplicate tree", buildFixture + buildFixture, bazelrcFixture, "duplicate launcherbase"},
		{"missing base", strings.ReplaceAll(buildFixture, "centos-stream-release", "other-release"), bazelrcFixture, "no centos-stream-release"},
		{"wrong base", strings.ReplaceAll(buildFixture, "9.0-38", "10.0-38"), bazelrcFixture, "unexpected base"},
		{"missing QEMU", strings.ReplaceAll(buildFixture, "qemu-kvm-core", "other-qemu"), bazelrcFixture, "missing QEMU"},
		{"wrong architecture", strings.ReplaceAll(buildFixture, "20.el9.aarch64", "20.el9.x86_64"), bazelrcFixture, "architecture x86_64"},
		{"malformed reference", strings.ReplaceAll(buildFixture, "qemu-kvm-core-17__", "qemu-kvm-core-17:"), bazelrcFixture, "unrecognized RPM"},
		{"computed RPM list", strings.ReplaceAll(buildFixture, "rpms = [", "rpms = select(["), bazelrcFixture, "no literal RPM list"},
		{"computed RPM entry", strings.ReplaceAll(buildFixture, "rpms = [", "rpms = [optional_rpms,"), bazelrcFixture, "nonliteral RPM dependencies"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseRows(tc.build, tc.rc)
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("got %v, want error containing %q", err, tc.message)
			}
		})
	}
}

func TestGenerateFromTagAndCheckWithoutWriting(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	git("init")
	if err := os.Mkdir(filepath.Join(repo, "rpm"), 0755); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(repo, "rpm", "BUILD.bazel"), buildFixture)
	write(filepath.Join(repo, ".bazelrc"), bazelrcFixture)
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-m", "release dependencies")
	git("-c", "tag.gpgsign=false", "tag", "v1.9.1")
	commit := git("rev-parse", "HEAD")
	modern, pins := modernFixture(t, buildFixture)
	write(filepath.Join(repo, "rpm", "BUILD.bazel"), modern)
	write(filepath.Join(repo, "rpms.json"), pins)
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-m", "migrate RPM layout")
	git("-c", "tag.gpgsign=false", "tag", "v1.10.0-rc.0")
	modernCommit := git("rev-parse", "HEAD")
	// Dirty checkout data must not change the release inventory.
	write(filepath.Join(repo, "rpm", "BUILD.bazel"), "invalid working tree")
	write(filepath.Join(repo, "rpms.json"), "invalid working tree")
	dir := t.TempDir()
	manifest, output := filepath.Join(dir, "releases.json"), filepath.Join(dir, "matrix.md")
	write(manifest, `["v1.9.1", "v1.10.0-rc.0"]`)
	if err := run(repo, manifest, output, false); err != nil {
		t.Fatal(err)
	}
	generated, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(generated), "`17:10.1.0-20.el9`") || !strings.Contains(string(generated), "/blob/"+commit+"/rpm/BUILD.bazel") {
		t.Fatalf("matrix lacks tagged versions or commit provenance: %s", generated)
	}
	for _, path := range []string{"rpm/BUILD.bazel", ".bazelrc", "rpms.json"} {
		if !strings.Contains(string(generated), "/blob/"+modernCommit+"/"+path) {
			t.Fatalf("missing tagged source link for %s: %s", path, generated)
		}
	}
	prereleaseLabel := "[v1.10.0-rc.0](https://github.com/kubevirt/kubevirt/releases/tag/v1.10.0-rc.0) (prerelease)"
	stableLabel := "[v1.9.1](https://github.com/kubevirt/kubevirt/releases/tag/v1.9.1)"
	if strings.Count(string(generated), prereleaseLabel+" |") != 2 || strings.Count(string(generated), stableLabel+" |") != 2 {
		t.Fatalf("release rows have incorrect prerelease labels: %s", generated)
	}
	if err := run(repo, manifest, output, true); err != nil {
		t.Fatal(err)
	}
	write(output, "stale matrix")
	if err := run(repo, manifest, output, true); err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Fatalf("check did not detect stale matrix: %v", err)
	}
	// A bad source must not replace previously published output.
	write(manifest, `["v1.9.2"]`)
	if err := run(repo, manifest, output, false); err == nil || !strings.Contains(err.Error(), "resolve release tag") {
		t.Fatalf("missing tag was accepted: %v", err)
	}
	git("branch", "v1.9.2")
	if err := run(repo, manifest, output, false); err == nil {
		t.Fatal("a branch was accepted in place of a release tag")
	}
	current, err := os.ReadFile(output)
	if err != nil || string(current) != "stale matrix" {
		t.Fatalf("check or failed generation modified output: %q, %v", current, err)
	}
}

// Exercise both layouts with every supported architecture and default userspace.
func TestRPMLayouts(t *testing.T) {
	var legacy strings.Builder
	for _, cs := range []string{"9", "10"} {
		for _, arch := range []string{"x86_64", "aarch64", "s390x"} {
			fmt.Fprintf(&legacy, "rpmtree(\n name = \"launcherbase_%s_cs%s\",\n rpms = [\n", arch, cs)
			for _, pkg := range []string{"centos-stream-release-0__" + cs + ".0-1.el" + cs, "libvirt-daemon-driver-qemu-0__11.10-1.el" + cs, "qemu-kvm-core-17__10.1-1.el" + cs, "passt-0__0__caret__20260611.ga9c61ff-1.el" + cs} {
				fmt.Fprintf(&legacy, " \"@%s.%s//rpm\",\n", pkg, arch)
			}
			if arch != "s390x" {
				firmware := "edk2-ovmf"
				if arch == "aarch64" {
					firmware = "edk2-aarch64"
				}
				fmt.Fprintf(&legacy, " \"@%s-0__20241117-8.el%s.noarch//rpm\",\n", firmware, cs)
			}
			legacy.WriteString("] ,\n)\n")
		}
	}
	modern, pins := modernFixture(t, legacy.String())
	for _, cs := range []string{"9", "10"} {
		t.Run(cs, func(t *testing.T) {
			rc := "build --define=centos_stream_version=" + cs + "\n"
			want, err := parseRows(legacy.String(), rc)
			if err != nil {
				t.Fatal(err)
			}
			got, err := parseRows(modern, rc, pins)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 3 || !reflect.DeepEqual(got, want) {
				t.Fatalf("layout mismatch: %+v, want %+v", got, want)
			}
			for _, r := range got {
				if r.distro != "CentOS Stream "+cs || r.versions[1] != "`17:10.1-1.el"+cs+"`" || r.versions[4] != "N/A" || r.versions[5] != "`0:0^20260611.ga9c61ff-1.el"+cs+"`" {
					t.Fatalf("incorrect versions: %+v", r)
				}
				if (r.arch == "s390x") != (r.versions[2] == "N/A") {
					t.Fatalf("incorrect firmware: %+v", r)
				}
			}
		})
	}
	for _, tc := range []struct{ name, pins, message string }{
		{"missing pins", "", "missing from rpms.json"},
		{"invalid JSON", "{", "rpms.json"},
		{"wrong repository", `{"name":"other","rpms":[{"name":"pkg"}]}`, "expected nonempty"},
		{"missing package", `{"name":"kubevirt-rpms","rpms":[{"name":"pkg"}]}`, "missing from rpms.json"},
		{"duplicate pin", `{"name":"kubevirt-rpms","rpms":[{"name":"pkg"},{"name":"pkg"}]}`, "duplicate RPM"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseRows(modern, bazelrcFixture, tc.pins)
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func modernFixture(t *testing.T, legacy string) (string, string) {
	t.Helper()
	names := []map[string]string{}
	seen := map[string]bool{}
	modern := rpmPattern.ReplaceAllStringFunc(legacy, func(label string) string {
		name := rpmPattern.FindStringSubmatch(label)[1]
		if !seen[name] {
			names = append(names, map[string]string{"name": name})
			seen[name] = true
		}
		return "\"@kubevirt-rpms//" + name + "\""
	})
	pins, err := json.Marshal(map[string]any{"name": "kubevirt-rpms", "rpms": names})
	if err != nil {
		t.Fatal(err)
	}
	return modern, string(pins)
}
