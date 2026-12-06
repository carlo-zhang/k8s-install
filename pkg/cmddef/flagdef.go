package cmddef

const (
	DefaultLogPath        = "/var/log/k8s-install.log"
	DefaultUpgradeLogPath = "/var/log/k8s-upgrade.log"
)

// /////////////////////////////
type AbstractFlags any

type GlobalFlags struct {
	AbstractFlags
	LogPath         string
	CustomShellPath string
	TinderHostIP    string
	StepSequence    string
	IsDebug         bool
	IsMiniReplicas  bool
}

type CommonFlags struct {
	AbstractFlags
	ClusterConf          string
	UpgradeSequence      string
	IsDryRun             bool
	IsSerial             bool
	IsMultiArch          bool
	MaxTasks             int
	UseOriginalRepo      bool
	UpdateGlobalKubeconf bool
	UpdateKindCerts      bool
	ShowFeatureGates     bool
}

type InstallAppFlags struct {
	AbstractFlags
	TargetPlatform string
	KindExternalIP string
}

type ImportArtifactFlags struct {
	AbstractFlags
	ISOPath     string
	OSPkgsPath  string
	OfflinePath string
}

type ImportAddonFlags struct {
	AbstractFlags
	AddonPath string
}

type RollbackAppFlags struct {
	AbstractFlags
	AppNames string
}

type ClusterResetFlags struct {
	AbstractFlags
	KindOnly bool
}

func SelectLogPath(cmd TopLevelCMD, globalFlags GlobalFlags, commonFlags CommonFlags) (logPath string) {
	logPath = globalFlags.LogPath
	if GetClusterOpsMode(cmd, &commonFlags) == Upgrade && logPath == DefaultLogPath {
		logPath = DefaultUpgradeLogPath
	}
	return
}
