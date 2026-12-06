package cmddef

import (
	"testing"
)

func TestGetClusterOpsMode(t *testing.T) {
	tests := []struct {
		name       string
		cmd        TopLevelCMD
		commonArgs *CommonFlags
		want       ClusterOpsMode
	}{
		{
			name: "ClusterReset command should return Reset mode",
			cmd:  ClusterReset,
			commonArgs: &CommonFlags{
				UpgradeSequence: "",
			},
			want: Reset,
		},
		{
			name: "Any command with UpgradeSequence should return Upgrade mode",
			cmd:  ClusterCreate,
			commonArgs: &CommonFlags{
				UpgradeSequence: "1,2,3",
			},
			want: Upgrade,
		},
		{
			name: "ClusterCreate command should return Install mode",
			cmd:  ClusterCreate,
			commonArgs: &CommonFlags{
				UpgradeSequence: "",
			},
			want: Install,
		},
		{
			name: "Other commands should return NOP mode",
			cmd:  InstallApp,
			commonArgs: &CommonFlags{
				UpgradeSequence: "",
			},
			want: NOP,
		},
		{
			name: "UpgradeSequence with spaces should still return Upgrade mode",
			cmd:  InstallApp,
			commonArgs: &CommonFlags{
				UpgradeSequence: "  1,2,3  ",
			},
			want: Upgrade,
		},
		{
			name: "Empty UpgradeSequence should not trigger Upgrade mode",
			cmd:  InstallApp,
			commonArgs: &CommonFlags{
				UpgradeSequence: "",
			},
			want: NOP,
		},
		{
			name: "Multiple other commands should return NOP mode",
			cmd:  ImportArtifact,
			commonArgs: &CommonFlags{
				UpgradeSequence: "",
			},
			want: NOP,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := GetClusterOpsMode(tt.cmd, tt.commonArgs)
			if got != tt.want {
				t.Errorf("GetClusterOpsMode() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTopLevelCMD_String(t *testing.T) {
	tests := []struct {
		name string
		cmd  TopLevelCMD
		want string
	}{
		{
			name: "ClusterCreate string representation",
			cmd:  ClusterCreate,
			want: "cluster-create",
		},
		{
			name: "ClusterReset string representation",
			cmd:  ClusterReset,
			want: "cluster-reset",
		},
		{
			name: "InstallApp string representation",
			cmd:  InstallApp,
			want: "install-app",
		},
		{
			name: "RollbackApp string representation",
			cmd:  RollbackApp,
			want: "rollback-app",
		},
		{
			name: "ManagementClusterCreate string representation",
			cmd:  ManagementClusterCreate,
			want: "management-cluster-create",
		},
		{
			name: "ImportArtifact string representation",
			cmd:  ImportArtifact,
			want: "import-artifact",
		},
		{
			name: "ImportAddon string representation",
			cmd:  ImportAddon,
			want: "import-addon",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(tt.cmd); got != tt.want {
				t.Errorf("TopLevelCMD.String() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestClusterOpsMode_String(t *testing.T) {
	tests := []struct {
		name string
		mode ClusterOpsMode
		want string
	}{
		{
			name: "Install string representation",
			mode: Install,
			want: "install",
		},
		{
			name: "Upgrade string representation",
			mode: Upgrade,
			want: "upgrade",
		},
		{
			name: "Reset string representation",
			mode: Reset,
			want: "reset",
		},
		{
			name: "NOP string representation",
			mode: NOP,
			want: "nop",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(tt.mode); got != tt.want {
				t.Errorf("ClusterOpsMode.String() = %v, want %v", got, tt.want)
			}
		})
	}
}
