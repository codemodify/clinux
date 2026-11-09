package sandbox

/*
#cgo pkg-config: libalpm libseccomp
#define _GNU_SOURCE
#include <alpm.h>
#include <seccomp.h>
#include <errno.h>
#include <stdlib.h>
#include <stdio.h>
#include <string.h>
#include <sys/ioctl.h>
#include <unistd.h>
#include <fcntl.h>
#include <linux/nsfs.h>
#include <linux/openat2.h>
#include <sys/syscall.h>
static int open_granted_directory(const char *path) {
 struct open_how how={.flags=O_PATH|O_DIRECTORY|O_CLOEXEC,.resolve=RESOLVE_NO_SYMLINKS|RESOLVE_NO_MAGICLINKS};
 return syscall(SYS_openat2,AT_FDCWD,path,&how,sizeof(how));
}
static int network_owner_namespace(int fd) { return ioctl(fd,NS_GET_USERNS); }

static void question(void *ctx, alpm_question_t *q) {
  switch(q->type) {
    case ALPM_QUESTION_REPLACE_PKG: q->replace.replace=1; break;
    case ALPM_QUESTION_CONFLICT_PKG: q->conflict.remove=1; break;
    case ALPM_QUESTION_CORRUPTED_PKG: q->corrupted.remove=1; break;
    case ALPM_QUESTION_SELECT_PROVIDER: q->select_provider.use_index=0; break;
    default: q->any.answer=0; break;
  }
}
static int log_errors = 0;
static void reset_log_errors(void) { log_errors = 0; }
static int count_log_errors(void) { return log_errors; }
static void logger(void *ctx, alpm_loglevel_t level, const char *fmt, va_list args) {
  if(level & ALPM_LOG_ERROR) log_errors++;
  if(level & (ALPM_LOG_ERROR|ALPM_LOG_WARNING)) { fputs("alpm: ",stderr);vfprintf(stderr,fmt,args); }
}
static int setup(alpm_handle_t *h) {
  alpm_option_set_questioncb(h,question,NULL);
  alpm_option_set_logcb(h,logger,NULL);
  // libalpm hook paths are absolute, not automatically rooted at /target.
  // Host hook definitions must not govern the candidate transaction.
  if(alpm_option_set_hookdirs(h,NULL)<0) return -1;
  if(alpm_option_add_hookdir(h,"/target/usr/share/libalpm/hooks/")<0) return -1;
  if(alpm_option_add_hookdir(h,"/target/etc/pacman.d/hooks/")<0) return -1;
  if(alpm_option_set_gpgdir(h,"/keyring")<0) return -1;
  if(alpm_option_add_cachedir(h,"/cache")<0) return -1;
  if(alpm_option_add_architecture(h,"x86_64")<0) return -1;
  if(alpm_option_set_default_siglevel(h,ALPM_SIG_PACKAGE|ALPM_SIG_DATABASE|ALPM_SIG_DATABASE_OPTIONAL)<0) return -1;
  alpm_option_set_local_file_siglevel(h,ALPM_SIG_PACKAGE);
  alpm_option_set_checkspace(h,1);
  alpm_option_set_parallel_downloads(h,3);
  // Outer namespace/mount isolation supplies the downloader boundary. Its
  // filesystem permits only the candidate/cache, never host credentials.
  alpm_option_set_disable_sandbox_filesystem(h,1);
  alpm_option_set_disable_sandbox_syscalls(h,1);
  return 0;
}
static int syscall_filter(int fd) {
  scmp_filter_ctx c=seccomp_init(SCMP_ACT_ALLOW);
  if(!c) return -1;
  seccomp_arch_add(c,SCMP_ARCH_X86);
  const char *denied[]={"ptrace","process_vm_readv","process_vm_writev","kexec_load","kexec_file_load","reboot","swapon","swapoff","init_module","finit_module","delete_module","bpf","perf_event_open","keyctl","add_key","request_key","open_by_handle_at","name_to_handle_at","userfaultfd","iopl","ioperm",NULL};
  for(int i=0;denied[i];i++) {
    int n=seccomp_syscall_resolve_name(denied[i]);
    if(n!=__NR_SCMP_ERROR && seccomp_rule_add(c,SCMP_ACT_ERRNO(EPERM),n,0)<0) {seccomp_release(c);return -1;}
  }
  int n=seccomp_syscall_resolve_name("ioctl");
  if(seccomp_rule_add(c,SCMP_ACT_ERRNO(EPERM),n,1,SCMP_A1(SCMP_CMP_EQ,0x5412))<0) {seccomp_release(c);return -1;}
  if(seccomp_rule_add(c,SCMP_ACT_ERRNO(EPERM),n,1,SCMP_A1(SCMP_CMP_EQ,0x541c))<0) {seccomp_release(c);return -1;}
  int rc=seccomp_export_bpf(c,fd);seccomp_release(c);return rc;
}
*/
import "C"

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"unsafe"
)

type Change struct {
	Name      string `json:"name"`
	Old       string `json:"old,omitempty"`
	New       string `json:"new,omitempty"`
	Download  int64  `json:"download_bytes,omitempty"`
	Installed int64  `json:"installed_bytes,omitempty"`
}
type Plan struct {
	Add       []Change `json:"add,omitempty"`
	Remove    []Change `json:"remove,omitempty"`
	Download  int64    `json:"download_bytes"`
	Installed int64    `json:"installed_bytes"`
	Digest    string   `json:"digest"`
	Explicit  []string `json:"explicit,omitempty"`
}
type engineRequest struct {
	Phase     string   `json:"phase"`
	Operation string   `json:"operation"`
	Packages  []string `json:"packages"`
	Mirrors   []string `json:"mirrors"`
	Expected  string   `json:"expected,omitempty"`
}

func cstring(s string) (*C.char, func()) {
	p := C.CString(s)
	return p, func() { C.free(unsafe.Pointer(p)) }
}
func alpmError(h *C.alpm_handle_t, where string) error {
	return fmt.Errorf("%s: %s", where, C.GoString(C.alpm_strerror(C.alpm_errno(h))))
}
func eachPkg(l *C.alpm_list_t) []*C.alpm_pkg_t {
	var out []*C.alpm_pkg_t
	for ; l != nil; l = l.next {
		out = append(out, (*C.alpm_pkg_t)(l.data))
	}
	return out
}
func pkgName(p *C.alpm_pkg_t) string    { return C.GoString(C.alpm_pkg_get_name(p)) }
func pkgVersion(p *C.alpm_pkg_t) string { return C.GoString(C.alpm_pkg_get_version(p)) }
func planDigest(p Plan) string {
	p.Digest = ""
	b, _ := json.Marshal(p)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func engineMain() error {
	if os.Geteuid() != 0 {
		return errors.New("package engine requires its isolated user namespace")
	}
	for _, mapping := range []string{"uid_map", "gid_map"} {
		b, err := os.ReadFile("/proc/self/" + mapping)
		if err != nil || strings.Contains(string(b), "4294967295") {
			return errors.New("refusing package engine in initial user namespace")
		}
		total := uint64(0)
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) == 3 {
				n, _ := strconv.ParseUint(f[2], 10, 64)
				total += n
			}
		}
		if total < 65537 {
			return fmt.Errorf("package installation requires at least 65536 subordinate IDs for %s in addition to the caller", mapping)
		}
	}
	b, err := os.ReadFile("/request")
	if err != nil {
		return err
	}
	var req engineRequest
	if err = json.Unmarshal(b, &req); err != nil {
		return err
	}
	// All operations that follow package-owned directory components happen
	// inside the installer mount namespace, never in the host filesystem.
	for _, path := range []string{"/target/var/lib/pacman", "/target/etc"} {
		if err = os.MkdirAll(path, 0755); err != nil {
			return err
		}
	}
	root, free := cstring("/target/")
	defer free()
	db, free := cstring("/target/var/lib/pacman/")
	defer free()
	var eno C.alpm_errno_t
	h := C.alpm_initialize(root, db, &eno)
	if h == nil {
		return fmt.Errorf("libalpm: %s", C.GoString(C.alpm_strerror(eno)))
	}
	defer C.alpm_release(h)
	if C.setup(h) < 0 {
		return alpmError(h, "configure")
	}
	for _, repo := range []string{"core", "extra"} {
		n, f := cstring(repo)
		d := C.alpm_register_syncdb(h, n, C.ALPM_SIG_USE_DEFAULT)
		f()
		if d == nil {
			return alpmError(h, "register repository")
		}
		for _, mirror := range req.Mirrors {
			url := strings.ReplaceAll(strings.ReplaceAll(mirror, "$repo", repo), "$arch", "x86_64")
			u, f := cstring(url)
			rc := C.alpm_db_add_server(d, u)
			f()
			if rc < 0 {
				return alpmError(h, "repository server")
			}
		}
	}
	if req.Phase == "plan" && req.Operation != "remove" {
		if C.alpm_db_update(h, C.alpm_get_syncdbs(h), 0) < 0 {
			return alpmError(h, "refresh official repositories")
		}
	}
	flags := C.int(C.ALPM_TRANS_FLAG_NEEDED)
	if req.Phase == "fetch" {
		flags |= C.ALPM_TRANS_FLAG_DOWNLOADONLY
	}
	if C.alpm_trans_init(h, flags) < 0 {
		return alpmError(h, "begin transaction")
	}
	defer C.alpm_trans_release(h)
	local := C.alpm_get_localdb(h)
	var requestedNames []string
	if req.Operation == "remove" {
		if err = planRemoval(h, req.Packages); err != nil {
			return err
		}
	} else {
		if C.alpm_sync_sysupgrade(h, 0) < 0 {
			return alpmError(h, "full update")
		}
		for _, name := range req.Packages {
			n, f := cstring(name)
			p := C.alpm_find_dbs_satisfier(h, C.alpm_get_syncdbs(h), n)
			f()
			if p == nil {
				return fmt.Errorf("no official Arch package/provider for %s", name)
			}
			requestedNames = append(requestedNames, pkgName(p))
			if C.alpm_add_pkg(h, p) < 0 && C.alpm_errno(h) != C.ALPM_ERR_TRANS_DUP_TARGET {
				return alpmError(h, "add "+name)
			}
		}
	}
	var data *C.alpm_list_t
	if C.alpm_trans_prepare(h, &data) < 0 {
		return alpmError(h, "prepare (dependency/conflict check)")
	}
	var plan Plan
	for _, name := range requestedNames {
		n, f := cstring(name)
		p := C.alpm_db_get_pkg(local, n)
		f()
		if p != nil && C.alpm_pkg_get_reason(p) == C.ALPM_PKG_REASON_DEPEND && req.Operation != "remove" {
			plan.Explicit = append(plan.Explicit, name)
		}
	}
	for _, p := range eachPkg(C.alpm_trans_get_add(h)) {
		n := C.alpm_pkg_get_name(p)
		old := C.alpm_db_get_pkg(local, n)
		c := Change{Name: pkgName(p), New: pkgVersion(p), Download: int64(C.alpm_pkg_get_size(p)), Installed: int64(C.alpm_pkg_get_isize(p))}
		if old != nil {
			c.Old = pkgVersion(old)
			plan.Installed -= int64(C.alpm_pkg_get_isize(old))
		}
		plan.Add = append(plan.Add, c)
		plan.Download += c.Download
		plan.Installed += c.Installed
	}
	for _, p := range eachPkg(C.alpm_trans_get_remove(h)) {
		c := Change{Name: pkgName(p), Old: pkgVersion(p), Installed: int64(C.alpm_pkg_get_isize(p))}
		plan.Remove = append(plan.Remove, c)
		plan.Installed -= c.Installed
	}
	sort.Slice(plan.Add, func(i, j int) bool { return plan.Add[i].Name < plan.Add[j].Name })
	sort.Slice(plan.Remove, func(i, j int) bool { return plan.Remove[i].Name < plan.Remove[j].Name })
	plan.Digest = planDigest(plan)
	if req.Expected != "" && req.Expected != plan.Digest {
		return errors.New("resolved transaction changed after confirmation; refusing to apply")
	}
	if req.Phase == "fetch" || req.Phase == "apply" {
		C.reset_log_errors()
		if (len(plan.Add) > 0 || len(plan.Remove) > 0) && C.alpm_trans_commit(h, &data) < 0 {
			return alpmError(h, "commit")
		}
		if req.Phase == "apply" && C.count_log_errors() != 0 {
			return errors.New("candidate transaction reported errors (including package hooks); activation refused")
		}
		if req.Phase == "apply" && req.Operation != "remove" {
			for _, name := range requestedNames {
				n, f := cstring(name)
				p := C.alpm_db_get_pkg(local, n)
				f()
				if p != nil && C.alpm_pkg_set_reason(p, C.ALPM_PKG_REASON_EXPLICIT) < 0 {
					return alpmError(h, "explicit package reason")
				}
			}
		}
	} else if req.Phase != "plan" {
		return errors.New("unknown engine phase")
	}
	if req.Phase == "apply" {
		if err = materializeRoot("/target"); err != nil {
			return err
		}
	}
	return writeJSON("/result/plan.json", plan)
}

func planRemoval(h *C.alpm_handle_t, names []string) error {
	local := C.alpm_get_localdb(h)
	packages := eachPkg(C.alpm_db_get_pkgcache(local))
	remove := map[string]bool{}
	protected := map[string]bool{}
	// Protect the minimal runtime and all its hard dependencies, including
	// providers. User applications can never remove the management substrate.
	var protect func(*C.alpm_pkg_t)
	protect = func(p *C.alpm_pkg_t) {
		if p == nil || protected[pkgName(p)] {
			return
		}
		protected[pkgName(p)] = true
		for l := C.alpm_pkg_get_depends(p); l != nil; l = l.next {
			dep := C.alpm_dep_compute_string((*C.alpm_depend_t)(l.data))
			q := C.alpm_find_satisfier(C.alpm_db_get_pkgcache(local), dep)
			C.free(unsafe.Pointer(dep))
			protect(q)
		}
	}
	for _, name := range essential {
		n, f := cstring(name)
		protect(C.alpm_db_get_pkg(local, n))
		f()
	}
	for _, name := range names {
		if protected[name] {
			return fmt.Errorf("%s is part of the protected minimal runtime", name)
		}
		n, f := cstring(name)
		p := C.alpm_db_get_pkg(local, n)
		f()
		if p == nil {
			return fmt.Errorf("package %s is not installed", name)
		}
		remove[name] = true
	}
	// Cleanup only dependencies made unneeded by this removal, not pre-existing
	// orphan packages. Optional-dependency consumers count as references.
	changed := true
	for changed {
		changed = false
		for _, p := range packages {
			name := pkgName(p)
			if remove[name] || protected[name] || C.alpm_pkg_get_reason(p) != C.ALPM_PKG_REASON_DEPEND {
				continue
			}
			refs := C.alpm_pkg_compute_requiredby(p)
			opts := C.alpm_pkg_compute_optionalfor(p)
			hadRemoved, retained := false, false
			for _, list := range []*C.alpm_list_t{refs, opts} {
				for l := list; l != nil; l = l.next {
					n := C.GoString((*C.char)(l.data))
					if remove[n] {
						hadRemoved = true
					} else {
						retained = true
					}
					C.free(l.data)
				}
				C.alpm_list_free(list)
			}
			if hadRemoved && !retained {
				remove[name] = true
				changed = true
			}
		}
	}
	for _, p := range packages {
		if remove[pkgName(p)] && C.alpm_remove_pkg(h, p) < 0 {
			return alpmError(h, "remove target")
		}
	}
	return nil
}

func seccompFile() (*os.File, error) {
	f, err := os.CreateTemp("", "coda-seccomp-")
	if err != nil {
		return nil, err
	}
	os.Remove(f.Name())
	if C.syscall_filter(C.int(f.Fd())) < 0 {
		f.Close()
		return nil, errors.New("could not build mandatory seccomp filter")
	}
	if _, err = f.Seek(0, 0); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func hasTerminal() bool { return C.isatty(0) == 1 }

func networkOwner(netns *os.File) (*os.File, error) {
	fd := C.network_owner_namespace(C.int(netns.Fd()))
	if fd < 0 {
		return nil, errors.New("cannot open owning user namespace of sandbox network")
	}
	return os.NewFile(uintptr(fd), "network-userns"), nil
}

func grantDirectory(path string) (*os.File, error) {
	p, f := cstring(path)
	defer f()
	fd := C.open_granted_directory(p)
	if fd < 0 {
		return nil, fmt.Errorf("cannot securely open granted directory %s", path)
	}
	return os.NewFile(uintptr(fd), path), nil
}
