package selinux

import (
	"bytes"
	"io"
	"testing"
)

// FuzzParse feeds Parse the policy text an untrusted image can ship. Parse may
// reject it, but neither Parse nor a Lookup on what it accepted may panic.
func FuzzParse(f *testing.F) {
	for _, seed := range []struct{ contexts, subs string }{
		{"/usr/bin/bash system_u:object_r:shell_exec_t:s0\n", ""},
		{"/usr/lib/lib\\.so -- system_u:object_r:lib_t:s0\n", ""},
		{"/usr(/.*)? system_u:object_r:usr_t:s0\n/a?quota\\.user -- system_u:object_r:quota_db_t:s0\n", ""},
		{"/x/one|/y/[a-z]+ system_u:object_r:alt_t:s0\n", ""},
		{"/ -d system_u:object_r:root_t:s0\n/proc(/.*)? <<none>>\n", ""},
		{"/usr/lib(/.*)? system_u:object_r:lib_t:s0\n", "/usr/lib64 /usr/lib\n"},
		{"# comment\n\n  # indented comment\n/.* system_u:object_r:default_t:s0\n", "# comment\n/home /var/home\n"},
		{"/x(?=y) ctx\n", ""}, // rejected: unsupported regular expression
		{"/x -z ctx\n", ""},   // rejected: bad file type
		{"/x\n", ""},          // rejected: missing context
	} {
		f.Add([]byte(seed.contexts), []byte(seed.subs))
	}
	f.Fuzz(func(t *testing.T, contexts, subs []byte) {
		c, err := Parse([]io.Reader{bytes.NewReader(contexts)}, []io.Reader{bytes.NewReader(subs)})
		if err != nil {
			return
		}
		if c == nil {
			t.Fatal("Parse returned nil Contexts without an error")
		}
		for _, path := range []string{"", "/", "/usr/bin/bash", "/usr/lib64/lib.so", "/home/user/a b", "/x/\xff\n"} {
			for _, ftype := range []byte("-dl") {
				c.Lookup(path, ftype)
			}
		}
	})
}
