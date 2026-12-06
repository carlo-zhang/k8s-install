package cmddef

import "strings"

type TopLevelCMD string // alias InstallMode

const (
	ClusterCreate           TopLevelCMD = "cluster-create"
	ClusterReset            TopLevelCMD = "cluster-reset"
	InstallApp              TopLevelCMD = "install-app"
	RollbackApp             TopLevelCMD = "rollback-app"
	ManagementClusterCreate TopLevelCMD = "management-cluster-create"
	ImportArtifact          TopLevelCMD = "import-artifact"
	ImportAddon             TopLevelCMD = "import-addon"
)

const (
	StepKindPrepareCluster = iota + 1
	StepKindInstallTool
	StepKindLoadMinioFiles
	StepKindLoadOfflineImages
	StepKindLoadHelmCharts
	StepKubeanInstallGlobalCluster
)

type ClusterOpsMode string

const (
	Install ClusterOpsMode = "install"
	Upgrade ClusterOpsMode = "upgrade"
	Reset   ClusterOpsMode = "reset"
	NOP     ClusterOpsMode = "nop"
)

func GetClusterOpsMode(cmd TopLevelCMD, commonArgs *CommonFlags) ClusterOpsMode {
	if cmd == ClusterReset {
		return Reset
	} else if len(strings.TrimSpace(commonArgs.UpgradeSequence)) != 0 {
		return Upgrade
	} else if cmd == ClusterCreate {
		return Install
	} else {
		return NOP
	}
}
