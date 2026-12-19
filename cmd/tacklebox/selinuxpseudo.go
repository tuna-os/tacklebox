package main

import (
	"os"

	"github.com/spf13/cobra"
	"github.com/tuna-os/tacklebox/internal/install"
)

// selinux-pseudo is an internal helper, not user-facing (hence Hidden): the
// per-env live build re-execs the tacklebox binary inside `podman unshare`
// to write a mksquashfs pseudo file that labels a mounted image rootfs from
// its own file_contexts (see install.InstallLive). The output stays empty for
// an image without an SELinux policy.
var selinuxPseudoCmd = &cobra.Command{
	Use:    "selinux-pseudo ROOT_DIR OUT_FILE",
	Short:  "Write a mksquashfs SELinux label pseudo file for a rootfs (internal)",
	Hidden: true,
	Args:   cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		exclude, _ := cmd.Flags().GetStringArray("exclude")
		prefix, _ := cmd.Flags().GetString("prefix")
		policyRoot, _ := cmd.Flags().GetString("policy-root")
		if policyRoot == "" {
			policyRoot = args[0]
		}
		f, err := os.OpenFile(args[1], os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		_, err = install.WriteSelinuxPseudoFileWithPolicy(args[0], policyRoot, prefix, exclude, f)
		return err
	},
}

func init() {
	selinuxPseudoCmd.Flags().StringArray("exclude", nil, "root-relative path to skip (repeatable)")
	selinuxPseudoCmd.Flags().String("prefix", "", "directory the root sits at inside the squashfs (combined layout)")
	selinuxPseudoCmd.Flags().String("policy-root", "", "read the SELinux policy from this tree instead of ROOT_DIR (delta layout)")
	rootCmd.AddCommand(selinuxPseudoCmd)
}
