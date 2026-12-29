//   Copyright 2021 Ettore Di Giacinto <mudler@mocaccino.org>
//
//   Licensed under the Apache License, Version 2.0 (the "License");
//   you may not use this file except in compliance with the License.
//   You may obtain a copy of the License at
//
//       http://www.apache.org/licenses/LICENSE-2.0
//
//   Unless required by applicable law or agreed to in writing, software
//   distributed under the License is distributed on an "AS IS" BASIS,
//   WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//   See the License for the specific language governing permissions and
//   limitations under the License.

package plugins_test

import (
	"fmt"
	"io"

	xpasswd "github.com/mauromorales/xpasswd/pkg/users"
	. "github.com/mudler/yip/pkg/plugins"
	"github.com/mudler/yip/pkg/schema"
	consoletests "github.com/mudler/yip/tests/console"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/format"
	"github.com/onsi/gomega/types"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/twpayne/go-vfs/v5"
	"github.com/twpayne/go-vfs/v5/vfst"
)

func HaveAllDefaultUsers() types.GomegaMatcher {
	return &HaveAllDefaultUsersMatcher{}
}

type HaveAllDefaultUsersMatcher struct {
	Reason string
}

func (matcher *HaveAllDefaultUsersMatcher) Match(actual interface{}) (bool, error) {
	for _, u := range []string{"root", "bin", "daemon", "mail", "ftp", "http", "systemd-coredump", "systemd-network",
		"systemd-oom", "systemd-journal-remote", "systemd-resolve", "systemd-timesync", "tss", "_talkd", "uuidd",
		"avahi", "named", "colord", "dnsmasq", "gdm", "geoclue", "git", "nm-openconnect", "nm-openvpn", "ntp",
		"openvpn", "polkitd", "rpc", "rpcuser", "rtkit", "usbmux", "nvidia-persistenced", "flatpak", "brltty",
		"gluster", "qemu", "libvirt-qemu", "fwupd", "passim", "cups", "saned", "last",
	} {
		actual := actual.(xpasswd.UserList)

		user := actual.Get(u)
		if user == nil {
			return false, fmt.Errorf("User %s not found", u)
		}
	}
	return true, nil
}

func (matcher *HaveAllDefaultUsersMatcher) FailureMessage(actual interface{}) string {
	if matcher.Reason == "" {
		return format.Message(actual, "to have all default users")
	} else {
		return matcher.Reason
	}
}

func (matcher *HaveAllDefaultUsersMatcher) NegatedFailureMessage(interface{}) string {
	if matcher.Reason == "" {
		return "not to have all default users"
	} else {
		return matcher.Reason
	}
}

var _ = Describe("User", func() {
	Context("parsing yip file", func() {
		testConsole := consoletests.TestConsole{}
		l := logrus.New()
		l.SetOutput(io.Discard)
		existingPasswd := `dbus:x:81:81:System Message Bus:/:/usr/bin/nologin
root:x:0:0::/root:/bin/bash
bin:x:1:1::/:/usr/bin/nologin
daemon:x:2:2::/:/usr/bin/nologin
mail:x:8:12::/var/spool/mail:/usr/bin/nologin
ftp:x:14:11::/srv/ftp:/usr/bin/nologin
http:x:33:33::/srv/http:/usr/bin/nologin
systemd-coredump:x:980:980:systemd Core Dumper:/:/usr/bin/nologin
systemd-network:x:979:979:systemd Network Management:/:/usr/bin/nologin
systemd-oom:x:978:978:systemd Userspace OOM Killer:/:/usr/bin/nologin
systemd-journal-remote:x:977:977:systemd Journal Remote:/:/usr/bin/nologin
systemd-resolve:x:976:976:systemd Resolver:/:/usr/bin/nologin
systemd-timesync:x:975:975:systemd Time Synchronization:/:/usr/bin/nologin
tss:x:974:974:tss user for tpm2:/:/usr/bin/nologin
uuidd:x:68:68::/:/usr/bin/nologin
_talkd:x:973:973:User for legacy talkd server:/:/usr/bin/nologin
avahi:x:972:972:Avahi mDNS/DNS-SD daemon:/:/usr/bin/nologin
named:x:40:40:BIND DNS Server:/:/usr/bin/nologin
colord:x:971:971:Color management daemon:/var/lib/colord:/usr/bin/nologin
dnsmasq:x:970:970:dnsmasq daemon:/:/usr/bin/nologin
gdm:x:120:120:Gnome Display Manager:/var/lib/gdm:/usr/bin/nologin
geoclue:x:969:969:Geoinformation service:/var/lib/geoclue:/usr/bin/nologin
git:x:968:968:git daemon user:/:/usr/bin/git-shell
nm-openconnect:x:967:967:NetworkManager OpenConnect:/:/usr/bin/nologin
nm-openvpn:x:966:966:NetworkManager OpenVPN:/:/usr/bin/nologin
ntp:x:87:87:Network Time Protocol:/var/lib/ntp:/bin/false
openvpn:x:965:965:OpenVPN:/:/usr/bin/nologin
polkitd:x:102:102:PolicyKit daemon:/:/usr/bin/nologin
rpc:x:32:32:Rpcbind Daemon:/var/lib/rpcbind:/usr/bin/nologin
rpcuser:x:34:34:RPC Service User:/var/lib/nfs:/usr/bin/nologin
rtkit:x:133:133:RealtimeKit:/proc:/usr/bin/nologin
usbmux:x:140:140:usbmux user:/:/usr/bin/nologin
nvidia-persistenced:x:143:143:NVIDIA Persistence Daemon:/:/usr/bin/nologin
flatpak:x:964:964:Flatpak system helper:/:/usr/bin/nologin
brltty:x:961:961:Braille Device Daemon:/var/lib/brltty:/usr/bin/nologin
gluster:x:960:960:GlusterFS daemons:/var/run/gluster:/usr/bin/nologin
qemu:x:959:959:QEMU user:/:/usr/bin/nologin
libvirt-qemu:x:957:957:Libvirt QEMU user:/:/usr/bin/nologin
fwupd:x:956:956:Firmware update daemon:/var/lib/fwupd:/usr/bin/nologin
passim:x:955:955:Local Caching Server:/usr/share/empty:/usr/bin/nologin
cups:x:209:209:cups helper user:/:/usr/bin/nologin
saned:x:953:953:SANE daemon user:/:/usr/bin/nologin
last:x:999:999:Test user for uid:/:/usr/bin/nologin
`
		BeforeEach(func() {
			testConsole.Reset()
		})
		It("writes subordinate uid and gid ranges idempotently", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{
				"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
				"/etc/subuid": "# allocated by image\n\nother:100000:65536\nfoo:200000:65536\nfoo:300000:65536\n",
				"/etc/subgid": "# allocated by image\n\nother:100000:65536\nfoo:200000:65536\n",
			})
			Expect(err).ShouldNot(HaveOccurred())
			defer cleanup()

			err = User(l, schema.Stage{Users: map[string]schema.User{
				"foo": {
					PasswordHash: `$fkekofe`,
					SubUID:       "400000:65536",
					SubGID:       "500000:65536",
				},
			}}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			subuid, err := fs.ReadFile("/etc/subuid")
			Expect(err).ShouldNot(HaveOccurred())
			Expect(string(subuid)).To(Equal("# allocated by image\n\nother:100000:65536\nfoo:400000:65536\n"))

			subgid, err := fs.ReadFile("/etc/subgid")
			Expect(err).ShouldNot(HaveOccurred())
			Expect(string(subgid)).To(Equal("# allocated by image\n\nother:100000:65536\nfoo:500000:65536\n"))

			err = User(l, schema.Stage{Users: map[string]schema.User{
				"foo": {SubUID: "400000:65536", SubGID: "500000:65536"},
			}}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())
			subuidAgain, err := fs.ReadFile("/etc/subuid")
			Expect(err).ShouldNot(HaveOccurred())
			Expect(subuidAgain).To(Equal(subuid))
			subgidAgain, err := fs.ReadFile("/etc/subgid")
			Expect(err).ShouldNot(HaveOccurred())
			Expect(subgidAgain).To(Equal(subgid))
		})

		It("writes subordinate ranges for an existing user", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{
				"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).ShouldNot(HaveOccurred())
			defer cleanup()

			err = User(l, schema.Stage{Users: map[string]schema.User{
				"root": {SubUID: "100000:65536", SubGID: "100000:65536"},
			}}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			subuid, err := fs.ReadFile("/etc/subuid")
			Expect(err).ShouldNot(HaveOccurred())
			Expect(string(subuid)).To(Equal("root:100000:65536\n"))
			subgid, err := fs.ReadFile("/etc/subgid")
			Expect(err).ShouldNot(HaveOccurred())
			Expect(string(subgid)).To(Equal("root:100000:65536\n"))
		})

		It("rejects malformed subordinate ranges", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{
				"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).ShouldNot(HaveOccurred())
			defer cleanup()

			err = User(l, schema.Stage{Users: map[string]schema.User{
				"root": {SubUID: "not-a-range"},
			}}, fs, &testConsole)
			Expect(err).To(MatchError(ContainSubstring("invalid subuid range")))
			_, err = fs.ReadFile("/etc/subuid")
			Expect(err).To(MatchError(ContainSubstring("no such file")))
		})

		It("rejects subordinate ranges that overflow the id space", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{
				"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).ShouldNot(HaveOccurred())
			defer cleanup()

			err = User(l, schema.Stage{Users: map[string]schema.User{
				"root": {SubUID: "4294967295:2"},
			}}, fs, &testConsole)
			Expect(err).To(MatchError(ContainSubstring("exceeds the 32-bit id space")))
			_, err = fs.ReadFile("/etc/subuid")
			Expect(err).To(MatchError(ContainSubstring("no such file")))
		})

		It("does not create subordinate id files when ranges are unset", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{
				"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).ShouldNot(HaveOccurred())
			defer cleanup()

			err = User(l, schema.Stage{Users: map[string]schema.User{
				"root": {},
			}}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())
			_, err = fs.ReadFile("/etc/subuid")
			Expect(err).To(MatchError(ContainSubstring("no such file")))
			_, err = fs.ReadFile("/etc/subgid")
			Expect(err).To(MatchError(ContainSubstring("no such file")))
		})
		It("change user password", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			err = User(l, schema.Stage{
				Users: map[string]schema.User{"foo": {PasswordHash: `$fkekofe`, SSHAuthorizedKeys: []string{"github:mudler", "efafeeafea,t,t,pgl3,pbar"}}},
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			shadow, err := fs.ReadFile("/etc/shadow")
			Expect(err).ShouldNot(HaveOccurred())
			Expect(err).ShouldNot(HaveOccurred())
			group, err := fs.ReadFile("/etc/group")
			Expect(err).ShouldNot(HaveOccurred())

			passdRaw, _ := fs.RawPath("/etc/passwd")

			list := xpasswd.NewUserList()
			list.SetPath(passdRaw)
			err = list.Load()
			Expect(err).ShouldNot(HaveOccurred())
			Expect(list).To(HaveAllDefaultUsers())

			Expect(string(group)).Should(Equal("foo:x:1000:foo\n"))

			Expect(string(shadow)).Should(ContainSubstring("foo:$fkekofe:"))
			foo := list.Get("foo")
			Expect(foo).ToNot(BeNil())
			Expect(foo.RealName()).To(Equal("Created by entities"))
			Expect(foo.HomeDir()).To(Equal("/home/foo"))
			Expect(foo.Shell()).To(Equal("/bin/sh"))
			Expect(foo.Password()).To(Equal("x"))
			// Last user in the default passwd test data is 999 so this should be 100
			Expect(foo.UID()).To(Equal(1000))

			file, err := fs.Open("/home/foo/.ssh/authorized_keys")
			Expect(err).ShouldNot(HaveOccurred())

			b, err := io.ReadAll(file)
			Expect(err).ShouldNot(HaveOccurred())
			Expect(string(b)).Should(ContainSubstring("ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQDR9zjXvyzg1HFMC7RT4LgtR+YGstxWDPPRoAcNrAWjtQcJVrcVo4WLFnT0BMU5mtMxWSrulpC6yrwnt2TE3Ul86yMxO2hbSyGP/xOdYm/nQzufY49rd3tKeJl1+6DkczuPa+XYh1GBcW5E2laNM5ZK+RjABppMpDgmnrM3AsGNE6G8RSuUvc/6Rwt61ma+jak3F5YMj4kwr5PhY2MTPo2YshsL3ouRXP/uPsbaBM6AdQakjWGJR8tPbrnHenzF65813d9zuY4y78TG0AHfomx9btmha7Mc0YF+BpELnvSQLlYrlRY/ziGhP65aQc8lFMc+XBnHeaXF4NHnzq6dIH2D"))
			Expect(string(b)).Should(ContainSubstring("efafeeafea,t,t,pgl3,pbar"))
		})

		It("set UID and Lockpasswd", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			err = User(l, schema.Stage{
				Users: map[string]schema.User{"foo": {
					PasswordHash: `$fkekofe`,
					LockPasswd:   true,
					UID:          "5000",
					Homedir:      "/run/foo",
					Shell:        "/bin/bash",
				}},
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			shadow, err := fs.ReadFile("/etc/shadow")
			Expect(err).ShouldNot(HaveOccurred())
			group, err := fs.ReadFile("/etc/group")
			Expect(err).ShouldNot(HaveOccurred())

			passdRaw, _ := fs.RawPath("/etc/passwd")

			list := xpasswd.NewUserList()
			list.SetPath(passdRaw)
			err = list.Load()
			Expect(err).ShouldNot(HaveOccurred())
			Expect(list).To(HaveAllDefaultUsers())

			Expect(string(group)).Should(Equal("foo:x:1000:foo\n"))

			Expect(string(shadow)).Should(ContainSubstring("foo:!:"))
			foo := list.Get("foo")
			Expect(foo).ToNot(BeNil())

			Expect(foo.RealName()).To(Equal("Created by entities"))
			Expect(foo.HomeDir()).To(Equal("/run/foo"))
			Expect(foo.Shell()).To(Equal("/bin/bash"))
			Expect(foo.Password()).To(Equal("x"))
			// we specifically set this UID()
			Expect(foo.UID()).To(Equal(5000))

		})

		It("set UID and GID explicitly", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			err = User(l, schema.Stage{
				Users: map[string]schema.User{"foo": {
					PasswordHash: `$fkekofe`,
					UID:          "5000",
					GID:          "6000",
					Homedir:      "/run/foo",
					Shell:        "/bin/bash",
				}},
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			group, err := fs.ReadFile("/etc/group")
			Expect(err).ShouldNot(HaveOccurred())
			Expect(string(group)).Should(Equal("foo:x:6000:foo\n"))

			passwdRaw, _ := fs.RawPath("/etc/passwd")
			list := xpasswd.NewUserList()
			list.SetPath(passwdRaw)
			Expect(list.Load()).ShouldNot(HaveOccurred())
			foo := list.Get("foo")
			Expect(foo).ToNot(BeNil())
			Expect(foo.UID()).To(Equal(5000))
			gid, err := foo.GID()
			Expect(err).ShouldNot(HaveOccurred())
			Expect(gid).To(Equal(6000))
		})

		It("set GID without UID assigns explicit gid and generated uid", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			err = User(l, schema.Stage{
				Users: map[string]schema.User{"foo": {
					PasswordHash: `$fkekofe`,
					GID:          "7000",
					Homedir:      "/run/foo",
					Shell:        "/bin/bash",
				}},
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			group, err := fs.ReadFile("/etc/group")
			Expect(err).ShouldNot(HaveOccurred())
			Expect(string(group)).Should(Equal("foo:x:7000:foo\n"))

			passwdRaw, _ := fs.RawPath("/etc/passwd")
			list := xpasswd.NewUserList()
			list.SetPath(passwdRaw)
			Expect(list.Load()).ShouldNot(HaveOccurred())
			foo := list.Get("foo")
			Expect(foo).ToNot(BeNil())
			gid, err := foo.GID()
			Expect(err).ShouldNot(HaveOccurred())
			Expect(gid).To(Equal(7000))
		})

		It("ignores explicit gid when primary_group names an existing system group", func() {
			// primary_group wins over an explicit gid because rewriting a
			// well-known group's numeric gid would silently break every file
			// already owned by that gid on the system.
			// If the caller wants a pinned gid for the user's own group, they
			// should leave primary_group empty.
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			err = User(l, schema.Stage{
				Users: map[string]schema.User{"foo": {
					PasswordHash: `$fkekofe`,
					PrimaryGroup: "root",
					GID:          "6000",
					Homedir:      "/run/foo",
				}},
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			group, err := fs.ReadFile("/etc/group")
			Expect(err).ShouldNot(HaveOccurred())
			// The user's primary group is root (looked up from the host); the
			// explicit gid 6000 is intentionally NOT applied.
			Expect(string(group)).ShouldNot(ContainSubstring(":6000:"))
		})

		It("returns an error when gid is not a number", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			err = User(l, schema.Stage{
				Users: map[string]schema.User{"foo": {
					PasswordHash: `$fkekofe`,
					GID:          "notanumber",
					Homedir:      "/run/foo",
				}},
			}, fs, &testConsole)
			Expect(err).Should(HaveOccurred())
			Expect(err.Error()).Should(ContainSubstring("invalid gid defined"))
		})

		It("edits already existing user password", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{"/etc/passwd": existingPasswd,
				"/etc/shadow": `foo:$6$rfBd56ti$7juhxebonsy.GiErzyxZPkbm.U4lUlv/59D2pvFqlbjVqyJP5f4VgP.EX3FKAeGTAr.GVf0jQmy9BXAZL5mNJ1:18820::::::
rancher:$6$2SMtYvSg$wL/zzuT4m3uYkHWO1Rl4x5U6BeGu9IfzIafueinxnNgLFHI34En35gu9evtlhizsOxRJLaTfy0bWFZfm2.qYu1:18820::::::`,
				"/etc/group": "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			err = User(l, schema.Stage{
				Users: map[string]schema.User{"foo": {PasswordHash: `$fkekofe`, Homedir: "/home/foo", SSHAuthorizedKeys: []string{"github:mudler", "efafeeafea,t,t,pgl3,pbar"}}},
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			shadow, err := fs.ReadFile("/etc/shadow")
			Expect(err).ShouldNot(HaveOccurred())
			group, err := fs.ReadFile("/etc/group")
			Expect(err).ShouldNot(HaveOccurred())

			passdRaw, _ := fs.RawPath("/etc/passwd")

			list := xpasswd.NewUserList()
			list.SetPath(passdRaw)
			err = list.Load()
			Expect(err).ShouldNot(HaveOccurred())
			Expect(list).To(HaveAllDefaultUsers())

			Expect(string(group)).Should(Equal("foo:x:1000:foo\n"))

			Expect(string(shadow)).Should(ContainSubstring("foo:$fkekofe:"))
			foo := list.Get("foo")
			Expect(foo).ToNot(BeNil())

			Expect(foo.RealName()).To(Equal("Created by entities"))
			Expect(foo.HomeDir()).To(Equal("/home/foo"))
			Expect(foo.Shell()).To(Equal("/bin/sh"))
			Expect(foo.Password()).To(Equal("x"))
			// first free UID() is 1000
			Expect(foo.UID()).To(Equal(1000))

			file, err := fs.Open("/home/foo/.ssh/authorized_keys")
			Expect(err).ShouldNot(HaveOccurred())

			b, err := io.ReadAll(file)
			Expect(err).ShouldNot(HaveOccurred())
			Expect(string(b)).Should(ContainSubstring("ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQDR9zjXvyzg1HFMC7RT4LgtR+YGstxWDPPRoAcNrAWjtQcJVrcVo4WLFnT0BMU5mtMxWSrulpC6yrwnt2TE3Ul86yMxO2hbSyGP/xOdYm/nQzufY49rd3tKeJl1+6DkczuPa+XYh1GBcW5E2laNM5ZK+RjABppMpDgmnrM3AsGNE6G8RSuUvc/6Rwt61ma+jak3F5YMj4kwr5PhY2MTPo2YshsL3ouRXP/uPsbaBM6AdQakjWGJR8tPbrnHenzF65813d9zuY4y78TG0AHfomx9btmha7Mc0YF+BpELnvSQLlYrlRY/ziGhP65aQc8lFMc+XBnHeaXF4NHnzq6dIH2D"))
			Expect(string(b)).Should(ContainSubstring("efafeeafea,t,t,pgl3,pbar"))
		})

		It("preserves password aging fields when editing an existing user password", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{"/etc/passwd": existingPasswd,
				"/etc/shadow": `foo:$6$rfBd56ti$7juhxebonsy.GiErzyxZPkbm.U4lUlv/59D2pvFqlbjVqyJP5f4VgP.EX3FKAeGTAr.GVf0jQmy9BXAZL5mNJ1:18820:1:365:14:30:20000:
rancher:$6$2SMtYvSg$wL/zzuT4m3uYkHWO1Rl4x5U6BeGu9IfzIafueinxnNgLFHI34En35gu9evtlhizsOxRJLaTfy0bWFZfm2.qYu1:18820::::::`,
				"/etc/group": "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			err = User(l, schema.Stage{
				Users: map[string]schema.User{"foo": {PasswordHash: `$fkekofe`, Homedir: "/home/foo"}},
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			shadow, err := fs.ReadFile("/etc/shadow")
			Expect(err).ShouldNot(HaveOccurred())

			// password is updated
			Expect(string(shadow)).Should(ContainSubstring("foo:$fkekofe:"))
			// the minimum/maximum age, warn, inactive and expire fields are preserved
			Expect(string(shadow)).Should(ContainSubstring(":1:365:14:30:20000:"))
		})

		It("adds users to group", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{"/etc/passwd": existingPasswd,
				"/etc/shadow": ``,
				"/etc/group":  "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			err = User(l, schema.Stage{
				Users: map[string]schema.User{"admin": {PasswordHash: `$fkekofe`, Homedir: "/home/foo", SSHAuthorizedKeys: []string{"github:mudler", "efafeeafea,t,t,pgl3,pbar"}}},
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			err = User(l, schema.Stage{
				Users: map[string]schema.User{"bar": {Groups: []string{"admin"}, PasswordHash: `$fkekofe`, Homedir: "/home/foo", SSHAuthorizedKeys: []string{"github:mudler", "efafeeafea,t,t,pgl3,pbar"}}},
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			group, err := fs.ReadFile("/etc/group")
			Expect(err).ShouldNot(HaveOccurred())

			Expect(string(group)).Should(Equal("admin:x:1000:admin,bar\nbar:x:1001:bar\n"))

			err = User(l, schema.Stage{
				Users: map[string]schema.User{"baz": {Homedir: "/home/foo", Groups: []string{"admin"}}},
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			group, err = fs.ReadFile("/etc/group")
			Expect(err).ShouldNot(HaveOccurred())

			Expect(string(group)).Should(Equal("admin:x:1000:admin,bar,baz\nbar:x:1001:bar\nbaz:x:1002:baz\n"))

		})

		It("adds an existing user to the requested groups, keeping the other members", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{
				"/etc/passwd": existingPasswd,
				"/etc/shadow": "root:$fkekofe:19000:0:99999:7:::\n",
				"/etc/group":  "admin:x:900:foo\nplugdev:x:46:\nother:x:47:foo\n",
			})
			Expect(err).ShouldNot(HaveOccurred())
			defer cleanup()

			// Twice, because a stage runs again on every boot
			for i := 0; i < 2; i++ {
				err = User(l, schema.Stage{Users: map[string]schema.User{
					"root": {Groups: []string{"admin", "plugdev"}},
				}}, fs, &testConsole)
				Expect(err).ShouldNot(HaveOccurred())
			}

			group, err := fs.ReadFile("/etc/group")
			Expect(err).ShouldNot(HaveOccurred())
			Expect(string(group)).To(Equal("admin:x:900:foo,root\nplugdev:x:46:root\nother:x:47:foo\n"))

			shadow, err := fs.ReadFile("/etc/shadow")
			Expect(err).ShouldNot(HaveOccurred())
			Expect(string(shadow)).To(Equal("root:$fkekofe:19000:0:99999:7:::\n"))
		})

		DescribeTable("warns about a group that does not exist and applies the others",
			func(username string) {
				fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{
					"/etc/passwd": existingPasswd,
					"/etc/shadow": "",
					"/etc/group":  "admin:x:900:\n",
				})
				Expect(err).ShouldNot(HaveOccurred())
				defer cleanup()

				logger, hook := logrustest.NewNullLogger()
				err = User(logger, schema.Stage{Users: map[string]schema.User{
					username: {Groups: []string{"plugdev", "admin"}},
				}}, fs, &testConsole)
				Expect(err).ShouldNot(HaveOccurred())

				group, err := fs.ReadFile("/etc/group")
				Expect(err).ShouldNot(HaveOccurred())
				Expect(string(group)).To(ContainSubstring("admin:x:900:" + username + "\n"))
				Expect(string(group)).ToNot(ContainSubstring("plugdev"))

				Expect(hook.AllEntries()).To(HaveLen(1))
				Expect(hook.LastEntry().Level).To(Equal(logrus.WarnLevel))
				Expect(hook.LastEntry().Message).To(And(ContainSubstring("plugdev"), ContainSubstring(username)))
			},
			Entry("for an existing user", "root"),
			Entry("for a new user", "yiptestuser"),
		)

		DescribeTable("warns when lock_passwd is ignored because the user exists",
			func(username string, lock bool, warnings int) {
				fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{
					"/etc/passwd": existingPasswd,
					"/etc/shadow": "",
					"/etc/group":  "",
				})
				Expect(err).ShouldNot(HaveOccurred())
				defer cleanup()

				logger, hook := logrustest.NewNullLogger()
				err = User(logger, schema.Stage{Users: map[string]schema.User{
					username: {PasswordHash: "$fkekofe", LockPasswd: lock},
				}}, fs, &testConsole)
				Expect(err).ShouldNot(HaveOccurred())

				Expect(hook.AllEntries()).To(HaveLen(warnings))
				if warnings > 0 {
					Expect(hook.LastEntry().Level).To(Equal(logrus.WarnLevel))
					Expect(hook.LastEntry().Message).To(And(ContainSubstring("lock_passwd"), ContainSubstring(username)))
				}
			},
			Entry("existing user, lock requested", "root", true, 1),
			Entry("existing user, no lock requested", "root", false, 0),
			Entry("new user, the lock is applied", "yiptestuser", true, 0),
		)

		It("Recreates users with the same UID() and in order", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			users := map[string]schema.User{
				"foo": {PasswordHash: `$fkekofe`},
				"bar": {PasswordHash: `$fkekofe`},
				"x":   {PasswordHash: `$fkekofe`},
				"a":   {PasswordHash: `$fkekofe`},
			}

			err = User(l, schema.Stage{
				Users: users,
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			passdRaw, _ := fs.RawPath("/etc/passwd")
			list := xpasswd.NewUserList()
			list.SetPath(passdRaw)
			err = list.Load()
			Expect(err).ShouldNot(HaveOccurred())
			Expect(list).To(HaveAllDefaultUsers())

			a := list.Get("a")
			Expect(a).ToNot(BeNil())

			Expect(a.RealName()).To(Equal("Created by entities"))
			Expect(a.HomeDir()).To(Equal("/home/a"))
			Expect(a.Shell()).To(Equal("/bin/sh"))
			Expect(a.Password()).To(Equal("x"))
			// first free UID() is 1000
			Expect(a.UID()).To(Equal(1000))

			bar := list.Get("bar")
			Expect(bar).ToNot(BeNil())

			Expect(bar.RealName()).To(Equal("Created by entities"))
			Expect(bar.HomeDir()).To(Equal("/home/bar"))
			Expect(bar.Shell()).To(Equal("/bin/sh"))
			Expect(bar.Password()).To(Equal("x"))
			// Next UID()
			Expect(bar.UID()).To(Equal(1001))

			foo := list.Get("foo")
			Expect(foo).ToNot(BeNil())

			Expect(foo.RealName()).To(Equal("Created by entities"))
			Expect(foo.HomeDir()).To(Equal("/home/foo"))
			Expect(foo.Shell()).To(Equal("/bin/sh"))
			Expect(foo.Password()).To(Equal("x"))
			// first free UID() is 1000
			Expect(foo.UID()).To(Equal(1002))

			x := list.Get("x")
			Expect(x).ToNot(BeNil())

			Expect(x.RealName()).To(Equal("Created by entities"))
			Expect(x.HomeDir()).To(Equal("/home/x"))
			Expect(x.Shell()).To(Equal("/bin/sh"))
			Expect(x.Password()).To(Equal("x"))
			// first free UID() is 1000
			Expect(x.UID()).To(Equal(1003))

			// Manual calling cleanup so we start from scratch
			cleanup()

			fs, cleanup, err = vfst.NewTestFS(map[string]interface{}{"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			err = User(l, schema.Stage{
				Users: users,
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			passdRaw, _ = fs.RawPath("/etc/passwd")
			list = xpasswd.NewUserList()
			list.SetPath(passdRaw)
			err = list.Load()
			Expect(err).ShouldNot(HaveOccurred())
			Expect(list).To(HaveAllDefaultUsers())

			a = list.Get("a")
			Expect(a).ToNot(BeNil())

			Expect(a.RealName()).To(Equal("Created by entities"))
			Expect(a.HomeDir()).To(Equal("/home/a"))
			Expect(a.Shell()).To(Equal("/bin/sh"))
			Expect(a.Password()).To(Equal("x"))
			// first free UID() is 1000
			Expect(a.UID()).To(Equal(1000))

			bar = list.Get("bar")
			Expect(bar).ToNot(BeNil())

			Expect(bar.RealName()).To(Equal("Created by entities"))
			Expect(bar.HomeDir()).To(Equal("/home/bar"))
			Expect(bar.Shell()).To(Equal("/bin/sh"))
			Expect(bar.Password()).To(Equal("x"))
			// Next UID()
			Expect(bar.UID()).To(Equal(1001))

			foo = list.Get("foo")
			Expect(foo).ToNot(BeNil())

			Expect(foo.RealName()).To(Equal("Created by entities"))
			Expect(foo.HomeDir()).To(Equal("/home/foo"))
			Expect(foo.Shell()).To(Equal("/bin/sh"))
			Expect(foo.Password()).To(Equal("x"))
			// first free UID() is 1000
			Expect(foo.UID()).To(Equal(1002))

			x = list.Get("x")
			Expect(x).ToNot(BeNil())

			Expect(x.RealName()).To(Equal("Created by entities"))
			Expect(x.HomeDir()).To(Equal("/home/x"))
			Expect(x.Shell()).To(Equal("/bin/sh"))
			Expect(x.Password()).To(Equal("x"))
			// first free UID() is 1000
			Expect(x.UID()).To(Equal(1003))
		})

		It("Creates the user multiple times, keeping the same UID()", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			users := map[string]schema.User{
				"foo": {PasswordHash: `$fkekofe`},
			}

			err = User(l, schema.Stage{
				Users: users,
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())
			err = User(l, schema.Stage{
				Users: users,
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())
			err = User(l, schema.Stage{
				Users: users,
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())
			err = User(l, schema.Stage{
				Users: users,
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())
			err = User(l, schema.Stage{
				Users: users,
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			passdRaw, _ := fs.RawPath("/etc/passwd")
			list := xpasswd.NewUserList()
			list.SetPath(passdRaw)
			err = list.Load()
			Expect(err).ShouldNot(HaveOccurred())
			Expect(list).To(HaveAllDefaultUsers())

			foo := list.Get("foo")
			Expect(foo).ToNot(BeNil())

			Expect(foo.RealName()).To(Equal("Created by entities"))
			Expect(foo.HomeDir()).To(Equal("/home/foo"))
			Expect(foo.Shell()).To(Equal("/bin/sh"))
			Expect(foo.Password()).To(Equal("x"))
			// first free UID() is 1000, should have not changed
			Expect(foo.UID()).To(Equal(1000))
		})

		It("Creates the user multiple times, keeping the same UID(), even if a new users is added", func() {
			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			users := map[string]schema.User{
				"foo": {PasswordHash: `$fkekofe`},
			}

			err = User(l, schema.Stage{
				Users: users,
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			// Now we add a new user that is created BEFORE the foo users
			// They are created alphabetically btw
			users = map[string]schema.User{
				"a":   {PasswordHash: `$fkekofe`},
				"b":   {PasswordHash: `$fkekofe`},
				"foo": {PasswordHash: `$fkekofe`},
			}
			err = User(l, schema.Stage{
				Users: users,
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			passdRaw, _ := fs.RawPath("/etc/passwd")
			list := xpasswd.NewUserList()
			list.SetPath(passdRaw)
			err = list.Load()
			Expect(err).ShouldNot(HaveOccurred())
			Expect(list).To(HaveAllDefaultUsers())

			foo := list.Get("foo")
			Expect(foo).ToNot(BeNil())
			Expect(foo.RealName()).To(Equal("Created by entities"))
			Expect(foo.HomeDir()).To(Equal("/home/foo"))
			Expect(foo.Shell()).To(Equal("/bin/sh"))
			Expect(foo.Password()).To(Equal("x"))
			// first free UID() is 1000, should have not changed even with other new users getting new UID()s
			Expect(foo.UID()).To(Equal(1000))

			a := list.Get("a")
			Expect(a).ToNot(BeNil())

			Expect(a.RealName()).To(Equal("Created by entities"))
			Expect(a.HomeDir()).To(Equal("/home/a"))
			Expect(a.Shell()).To(Equal("/bin/sh"))
			Expect(a.Password()).To(Equal("x"))
			// Should have been created just after our foo user
			Expect(a.UID()).To(Equal(1001))

			b := list.Get("b")
			Expect(b).ToNot(BeNil())

			Expect(b.RealName()).To(Equal("Created by entities"))
			Expect(b.HomeDir()).To(Equal("/home/b"))
			Expect(b.Shell()).To(Equal("/bin/sh"))
			Expect(b.Password()).To(Equal("x"))
			// Should have been created just after our a user
			Expect(b.UID()).To(Equal(1002))

		})

		// Regression test for https://github.com/kairos-io/kairos/issues/2949
		//
		// On an immutable OS /etc/passwd is regenerated on every boot while /home
		// is persisted. When a new user is inserted alphabetically between two
		// existing users, the new user used to grab the lowest free uid, stealing
		// the uid that belonged to an existing (not yet processed) user's home
		// directory and swapping their uids (and corrupting home ownership).
		//
		// Mirrors the reproduction: start with users "a" (uid 1000) and "c"
		// (uid 1001) already having persistent home dirs (the two lowest free
		// ids), then add "b" in the middle. "b" must get a brand new uid (1002),
		// NOT steal "c"'s 1001.
		It("does not swap uids when a new user is inserted between existing ones", func() {
			// The two existing users own the two lowest free ids (1000, 1001).
			// Without the fix the new middle user "b" grabs the lowest free id
			// (1001), stealing it from "c" and corrupting home ownership.
			owners := map[string][2]int{
				"/home/yiptestuser1a": {1000, 1000},
				"/home/yiptestuser1c": {1001, 1001},
			}
			original := DefaultHomeDirResolver
			DefaultHomeDirResolver = fakeHomeDirResolver{owners: owners}
			defer func() { DefaultHomeDirResolver = original }()

			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{
				"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			err = User(l, schema.Stage{
				Users: map[string]schema.User{
					"yiptestuser1a": {PasswordHash: `$fkekofe`},
					"yiptestuser1b": {PasswordHash: `$fkekofe`}, // new user inserted in the middle
					"yiptestuser1c": {PasswordHash: `$fkekofe`},
				},
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			passdRaw, _ := fs.RawPath("/etc/passwd")
			list := xpasswd.NewUserList()
			list.SetPath(passdRaw)
			Expect(list.Load()).ShouldNot(HaveOccurred())

			a := list.Get("yiptestuser1a")
			Expect(a).ToNot(BeNil())
			// keeps the uid of its persistent home directory
			Expect(a.UID()).To(Equal(1000))

			c := list.Get("yiptestuser1c")
			Expect(c).ToNot(BeNil())
			// MUST keep the uid of its persistent home directory, not lose it to "b"
			Expect(c.UID()).To(Equal(1001))

			b := list.Get("yiptestuser1b")
			Expect(b).ToNot(BeNil())
			// gets a brand new uid, without stealing "a"'s or "c"'s
			Expect(b.UID()).To(Equal(1002))

			// The gid of a recreated user is also reused from its home directory
			// so that file ownership stays consistent across boots.
			Expect(a.GID()).To(Equal(1000))
			Expect(c.GID()).To(Equal(1001))
		})

		// Both an explicit gid AND a persistent home directory gid must be
		// respected as-is — neither can be silently reassigned, or the user
		// whose files already carry that gid would lose ownership. When they
		// coincide the two users share a numeric gid; Linux permits duplicate
		// gids and both users keep file access to their own home directory.
		It("respects both explicit gid and home-directory gid even when they collide", func() {
			owners := map[string][2]int{
				"/home/yiptestuser2a": {2000, 2000},
			}
			original := DefaultHomeDirResolver
			DefaultHomeDirResolver = fakeHomeDirResolver{owners: owners}
			defer func() { DefaultHomeDirResolver = original }()

			fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{
				"/etc/passwd": existingPasswd,
				"/etc/shadow": "",
				"/etc/group":  "",
			})
			Expect(err).Should(BeNil())
			defer cleanup()

			err = User(l, schema.Stage{
				Users: map[string]schema.User{
					"yiptestuser2a": {PasswordHash: `$fkekofe`},                 // home dir gid=2000, must be reused
					"yiptestuser2b": {PasswordHash: `$fkekofe`, GID: "2000"},    // explicit gid=2000, must be honored
				},
			}, fs, &testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			group, err := fs.ReadFile("/etc/group")
			Expect(err).ShouldNot(HaveOccurred())
			// Both users end up with gid 2000 — neither loses its established id.
			Expect(string(group)).Should(ContainSubstring("yiptestuser2a:x:2000:"))
			Expect(string(group)).Should(ContainSubstring("yiptestuser2b:x:2000:"))
		})
	})
})

// fakeHomeDirResolver simulates persistent home directories with a given owner
// without needing root to set real file ownership.
type fakeHomeDirResolver struct {
	owners map[string][2]int // path -> {uid, gid}
}

func (f fakeHomeDirResolver) Resolve(_ vfs.FS, path string) (int, int, bool) {
	o, ok := f.owners[path]
	if !ok {
		return 0, 0, false
	}
	return o[0], o[1], true
}
