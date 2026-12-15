package provision

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"text/template"

	"k8s-install/pkg/clusterconfig"
	"k8s-install/pkg/cmddef"
	"k8s-install/pkg/scripts"
	"k8s-install/pkg/utils"
	"k8s-install/pkg/version"

	"github.com/Masterminds/sprig"
	yaml "gopkg.in/yaml.v2"
)

type Provisioner struct {
	combinedScript              string
	steps                       []string
	updateKindClusterCertScript string
}

var TotalStepArray = []string{
	fmt.Sprintf("%d.kind-prepare-cluster", cmddef.StepKindPrepareCluster),
	fmt.Sprintf("%d.kind-install-tool", cmddef.StepKindInstallTool),
	fmt.Sprintf("%d.kind-load-minio-files", cmddef.StepKindLoadMinioFiles),
	fmt.Sprintf("%d.kind-load-offline-images", cmddef.StepKindLoadOfflineImages),
	fmt.Sprintf("%d.kind-load-helm-charts", cmddef.StepKindLoadHelmCharts),
	fmt.Sprintf("%d.kubean-install-global-cluster", cmddef.StepKubeanInstallGlobalCluster),
}

var StepAlias = map[string][]int{
	"tinder":  {cmddef.StepKindPrepareCluster, cmddef.StepKindInstallTool, cmddef.StepKindLoadMinioFiles, cmddef.StepKindLoadOfflineImages, cmddef.StepKindLoadHelmCharts},
	"cluster": {cmddef.StepKindPrepareCluster, cmddef.StepKindInstallTool, cmddef.StepKindLoadMinioFiles, cmddef.StepKindLoadOfflineImages, cmddef.StepKindLoadHelmCharts, cmddef.StepKubeanInstallGlobalCluster},
}

func NewProvisioner() (*Provisioner, error) {
	p := &Provisioner{
		combinedScript: scripts.WholeScripts,
	}
	p.steps = TotalStepArray
	return p, nil
}

// ///////////////////////////////
func (p *Provisioner) PrintSteps() {
	for _, s := range p.steps {
		fmt.Printf("%s\n", s)
	}
}

// ///////////////////////////////
// ///////////////////////////////////
// Get the bootstraperNodeIP
// //////////////////////////////////
func (p *Provisioner) getBootstraperNodeIP(tinderHostIP string) string {
	bootstraperNodeIP := tinderHostIP // manually specific other IP on tinder node
	if bootstraperNodeIP == "" {
		var err error
		bootstraperNodeIP, err = utils.GetOutboundIP()
		if err != nil {
			panic(err)
		}
	}
	return bootstraperNodeIP
}

// ////////////////////////////////////
// Build Kubean Config struct
// //////////////////////////////////
func (p *Provisioner) BuildKubeanClusterConfig(cmd cmddef.TopLevelCMD, clusterConf clusterconfig.ClusterConfig, debug bool, bootstraperNodeIP string, commonArgs *cmddef.CommonFlags) clusterconfig.KubeanClusterConfig {
	keyText := []byte{}
	if clusterConf.Spec.PrivateKeyPath != "" {
		key, err := os.ReadFile(clusterConf.Spec.PrivateKeyPath)
		if err != nil {
			panic(err)
		}
		keyText = key
	}

	kcc := clusterconfig.KubeanClusterConfig{
		KubeVersion:                   strings.TrimPrefix(clusterConf.Spec.K8SVersion, "v"),
		RenewCertsMode:                clusterConf.Spec.RenewCerts.Mode,
		OneTimeValidDays:              clusterConf.Spec.RenewCerts.OneTimeValidDays,
		BootstraperNodeIP:             bootstraperNodeIP,
		PrivateKeyEncode:              base64.StdEncoding.EncodeToString(keyText),
		KuBeanVersion:                 clusterConf.Spec.KubeanVersion,
		ImageRepo:                     clusterConf.Spec.ImagesAndCharts.ImageRepo,
		KuBeanJobImageRepo:            clusterConf.Spec.ImagesAndCharts.ImageRepo,
		BinaryRepo:                    clusterConf.Spec.Binaries.RepoEndpoint,
		RepoConfig:                    clusterConf.Spec.OSRepos,
		NetworkMode:                   clusterConf.Spec.Network.Cni,
		UseExternalDNSServer:          clusterconfig.UseExternalDNSServer,
		CRI:                           string(clusterConf.Spec.Cri.CriProvider),
		CRIVersion:                    clusterConf.Spec.Cri.CriVersion,
		ClusterCIDR:                   clusterConf.Spec.Network.ClusterCIDR,
		ServiceCIDR:                   clusterConf.Spec.Network.ServiceCIDR,
		NTPServers:                    clusterConf.Spec.NTPServers,
		AnsibleVerbose:                debug,
		OfflineMode:                   clusterConf.Spec.OSRepos.AccessType != clusterconfig.OfficialService,
		KubeanConfig:                  clusterConf.Spec.KubeanConfig,
		SkipContainerRuntimeProvision: clusterConf.Spec.Cri.SkipProvision,
		UseOriginalRepo:               commonArgs.UseOriginalRepo,
	}
	if enabled, _ := enableNodeSysctlTuning(clusterConf.Spec.KubeanConfig); enabled {
		kcc.EnableNodeSysctlTuning = true
	}
	kcc.ClusterOpsMode = cmddef.GetClusterOpsMode(cmd, commonArgs)

	regConf := &clusterConf.Spec.ImagesAndCharts
	if regConf.AccessType == clusterconfig.Builtin {
		kcc.NewRegistryDomainName = clusterConf.Spec.BootstrapNode // builtin时,火种节点的ip对应的域名
	}
	if regConf.AccessType == clusterconfig.External && clusterConf.Spec.Cri.CriProvider == clusterconfig.Containerd && len(regConf.ImageRepo) != 0 && len(regConf.ImageRepoUsername) != 0 && len(regConf.ImageRepoPassword) != 0 {
		kcc.ExternalRegistry = regConf.ImageRepo
		kcc.ExternalRegistryUsername = regConf.ImageRepoUsername
		kcc.ExternalRegistryPassword = regConf.ImageRepoPassword
	}
	kcc.ClusterName = clusterConf.Spec.ClusterName
	kcc.KuBeanJobImageRepo = "" // kind load image.tar
	kcc.NodeList = append(clusterConf.Spec.MasterNodes, clusterConf.Spec.WorkerNodes...)
	kcc.NodeList = append(kcc.NodeList, clusterConf.Spec.EtcdNodes...)
	// Set Master nodes
	for _, mm := range clusterConf.Spec.MasterNodes {
		kcc.MasterNodes = append(kcc.MasterNodes, mm.NodeName)
	}
	// Set Worker nodes
	for _, mw := range clusterConf.Spec.MasterNodes {
		kcc.WorkerNodes = append(kcc.WorkerNodes, mw.NodeName)
	}
	for _, mw := range clusterConf.Spec.WorkerNodes {
		kcc.WorkerNodes = append(kcc.WorkerNodes, mw.NodeName)
	}
	// Set Etcd nodes
	etcdNodes := clusterConf.Spec.EtcdNodes
	if len(clusterConf.Spec.EtcdNodes) == 0 {
		etcdNodes = clusterConf.Spec.MasterNodes
	}
	for _, node := range etcdNodes {
		kcc.EtcdNodes = append(kcc.EtcdNodes, node.NodeName)
	}

	kcc.AuditConfig = clusterConf.Spec.AuditConfig
	kcc.NetworkMode = clusterConf.Spec.Network.Cni
	p.SetInsecureRegistryList(&kcc, clusterConf)
	return kcc
}

func (p *Provisioner) SetInsecureRegistryList(kcc *clusterconfig.KubeanClusterConfig, clusterConf clusterconfig.ClusterConfig) {
	stringSet := make(map[string]struct{}, 0)
	stringSet[clusterConf.Spec.ImagesAndCharts.ImageRepo] = struct{}{}
	stringSet["https://"+clusterConf.Spec.BootstrapNode] = struct{}{}
	for key := range stringSet {
		if len(key) != 0 {
			kcc.InsecureRegistryList = append(kcc.InsecureRegistryList, key)
		}
	}
}

func (p *Provisioner) KubeanConfigRender(kubeanConf *clusterconfig.KubeanClusterConfig) (string, error) {
	templ, err := template.New("").Funcs(sprig.TxtFuncMap()).Parse(scripts.KubeanConfigYaml)
	if err != nil {
		return "", err
	}
	t := template.Must(templ, err)
	buf := &bytes.Buffer{}
	err = t.Execute(buf, kubeanConf)
	if err != nil {
		return "", err
	}
	return buf.String(), nil
}

func (p *Provisioner) KindConfigRender(tinderKind clusterconfig.TinderKind) (string, error) {
	templ, err := template.New("").Funcs(sprig.TxtFuncMap()).Parse(scripts.KindConfigYaml)
	t := template.Must(templ, err)
	buf := &bytes.Buffer{}
	err = t.Execute(buf, tinderKind)
	if err != nil {
		return "", err
	}
	return buf.String(), nil
}

func parseClusterConfig(commonArgs *cmddef.CommonFlags) (clusterconfig.ClusterConfig, error) {
	var err error
	clusterConf, err := clusterconfig.NewClusterConfig()
	if err != nil {
		return clusterConf, err
	}
	if len(commonArgs.ClusterConf) > 0 {
		if _, err := os.Stat(commonArgs.ClusterConf); err != nil {
			return clusterConf, err
		}
		clusterConf, err = clusterconfig.ParseClusterConfig(commonArgs.ClusterConf)
		if err != nil {
			return clusterConf, err
		}
	}
	return clusterConf, nil
}

func (p *Provisioner) Install(cmd cmddef.TopLevelCMD, globalArgs *cmddef.GlobalFlags, commonArgs *cmddef.CommonFlags,
	installAppArgs *cmddef.InstallAppFlags, importArtifactArgs *cmddef.ImportArtifactFlags, importAddonArgs *cmddef.ImportAddonFlags) error {
	if len(commonArgs.ClusterConf) == 0 && (cmd == cmddef.ClusterCreate || cmd == cmddef.ClusterReset) {
		return fmt.Errorf("please specify the clusterConfig.yml with the -c parameter")
	}
	clusterConf, err := parseClusterConfig(commonArgs)
	if err != nil {
		return err
	}

	const KubeanConfFile = "/tmp/KubeanConfig.yaml"
	const WholeScriptFile = "/tmp/installK8s.sh"
	const KindConfigFile = "/tmp/kind_config.yaml"

	// render files
	defer func() {
		_ = os.Remove(KubeanConfFile)
		_ = os.Remove(WholeScriptFile)
		_ = os.Remove(KindConfigFile)
	}()

	chain := clusterconfig.ValidatorChain{&clusterConf.Spec.Binaries,
		&clusterConf.Spec.ImagesAndCharts, &clusterConf.Spec.OSRepos, &clusterConf.Spec.TinderKind, &clusterConf}

	if err := chain.Validate(&clusterConf, cmd, *globalArgs, *commonArgs, *installAppArgs, *importArtifactArgs, *importAddonArgs); err != nil {
		return err
	}

	bootstrapNodeIp := p.getBootstraperNodeIP(globalArgs.TinderHostIP)
	cc := p.BuildKubeanClusterConfig(cmd, clusterConf, globalArgs.IsDebug, bootstrapNodeIp, commonArgs)

	// KuBean config Yaml to KubeanConfFile
	if err := p.PrepareKubeanConfig(cc, KubeanConfFile); err != nil {
		return err
	}

	// dump the Kind config from memory to local file 'KindConfigFile'
	if err := p.PrepareKindConfig(clusterConf, KindConfigFile); err != nil {
		return err
	}

	updateKindClusterCertScript, err := p.writeUpdateKindClusterCertScript()
	if err != nil {
		return err
	}
	p.updateKindClusterCertScript = updateKindClusterCertScript
	defer os.Remove(updateKindClusterCertScript)

	// Install Script !!
	envExport := ""
	envExport += p.RenderReadonlyEnvExport()
	envExport += p.RenderCommonEnvExport(cc, clusterConf, globalArgs, commonArgs, cmd, installAppArgs, importAddonArgs)
	envExport += p.RenderAirGapFolderEnvExport(clusterConf)
	envExport += p.RenderOSReposEnvExport(clusterConf)
	envExport += p.RenderImageAndChartsRepoEnvExport(clusterConf)
	envExport += p.RenderTinderNodeEnvExport(clusterConf, KubeanConfFile, KindConfigFile)
	if globalArgs.IsDebug {
		fmt.Fprintf(os.Stderr, "[DEBUG] exported environment variables: %v\n", envExport)
	}

	err = p.PrepareWholeScriptFile(commonArgs, WholeScriptFile)
	if err != nil && err.Error() == "dryrun" {
		return nil // no error and return
	}
	if err != nil {
		return err
	}
	ScriptToRun := WholeScriptFile

	// use custom script for debug...
	customShellPath, err := p.PrepareCustomShellPath(globalArgs)
	if err != nil {
		return err
	}
	if len(customShellPath) != 0 {
		ScriptToRun = customShellPath
	}

	// Run it!
	cmdStr := fmt.Sprintf("export %s; bash %s", envExport, ScriptToRun)
	if err := exec_shell(cmdStr, cmddef.SelectLogPath(cmd, *globalArgs, *commonArgs)); err != nil {
		return fmt.Errorf("failed to install Kubernetes; check the messages above: %v", err)
	}
	return nil
}

func (p *Provisioner) RenderReadonlyEnvExport() string {
	return fmt.Sprintf(" MODE_OFFICIAL_SERVICE=%s MODE_BUILTIN=%s MODE_EXTERNAL=%s MODE_NONE=%s ",
		clusterconfig.OfficialService, clusterconfig.Builtin, clusterconfig.External, clusterconfig.None)
}

func (p *Provisioner) RenderTinderNodeEnvExport(clusterConf clusterconfig.ClusterConfig, KubeanConfFile, KindConfigFile string) string {
	env := ""
	env += fmt.Sprintf("KindInstanceName=%s ", clusterConf.Spec.TinderKind.InstanceName)
	env += fmt.Sprintf("KubeanConfFile=%s ", KubeanConfFile)
	env += fmt.Sprintf("KindConfig=%v ", KindConfigFile)
	env += fmt.Sprintf("AdditionalSSLSubjectAltName=\"%s\" ", additionalSSLSubjectAltName(clusterConf.Spec.ImagesAndCharts.AdditionalSSLSubjectAltName))
	env += fmt.Sprintf("TinderResourcesMountPath=%s ", clusterConf.Spec.TinderKind.ResourcesMountPath)
	return env
}

func (p *Provisioner) RenderImageAndChartsRepoEnvExport(clusterConf clusterconfig.ClusterConfig) string {
	env := ""
	regConf := &clusterConf.Spec.ImagesAndCharts

	schemaRE := regexp.MustCompile("https?://")

	imageRepo, _ := url.Parse(clusterConf.Spec.ImagesAndCharts.ImageRepo)
	if regConf.AccessType == clusterconfig.External {
		env += fmt.Sprintf("ImageRepoAddressForAuth=%s ", schemaRE.ReplaceAllString(clusterConf.Spec.ImagesAndCharts.ImageRepo, ""))
		env += fmt.Sprintf("AuthUserNameForAuth=%s ", regConf.ImageRepoUsername)
		env += fmt.Sprintf("AuthPasswordBase64ForAuth=%s ", StringToBase64(regConf.ImageRepoPassword))
		env += fmt.Sprintf("RegistryUser=%s ", regConf.ImageRepoUsername)
		env += fmt.Sprintf("RegistryPwd=%s ", regConf.ImageRepoPassword)
	}
	env += fmt.Sprintf("Registry=%s ", schemaRE.ReplaceAllString(clusterConf.Spec.ImagesAndCharts.ImageRepo, ""))
	env += fmt.Sprintf("ImageRepoScheme=%s ", imageRepo.Scheme)
	env += fmt.Sprintf("ChartMuseumType=%s ", regConf.ChartRepoType)
	env += fmt.Sprintf("ChartMuseum=%s ", regConf.ChartRepo)
	env += fmt.Sprintf("ChartMuseumUser=%s ", regConf.ChartRepoUsername)
	env += fmt.Sprintf("ChartMuseumPwd=%s ", regConf.ChartRepoPassword)
	env += fmt.Sprintf("ChartRepoMode=%s ", regConf.AccessType)
	env += fmt.Sprintf("RegistryMode=%s ", regConf.AccessType)
	env += fmt.Sprintf("BinaryMode=%s ", clusterConf.Spec.Binaries.AccessType)
	env += fmt.Sprintf("ExternalBinaryRepoUsername=%s ", clusterConf.Spec.Binaries.RepoUsername)
	env += fmt.Sprintf("ExternalBinaryRepoPassword=%s ", clusterConf.Spec.Binaries.RepoPassword)
	env += fmt.Sprintf("BinaryRepository=%s ", clusterConf.Spec.Binaries.RepoEndpoint) // minio http address. http://a.b.c.d:9000/kubean
	return env
}

func quoteArtifactPath(path string) string {
	return "'" + strings.ReplaceAll(path, "'", "'\"'\"'") + "'"
}

func (p *Provisioner) RenderOSReposEnvExport(clusterConf clusterconfig.ClusterConfig) string {
	env := ""
	env += fmt.Sprintf("ISOPath=%s ", quoteArtifactPath(clusterConf.Spec.OSRepos.IsoPath))
	env += fmt.Sprintf("OSPackagePath=%s ", quoteArtifactPath(clusterConf.Spec.OSRepos.OSPackagePath))
	env += fmt.Sprintf("OSRepoEndpoint=%s ", clusterConf.Spec.OSRepos.RepoEndpoint)
	env += fmt.Sprintf("ExternalOSRepoUsername=%s ", clusterConf.Spec.OSRepos.RepoUsername)
	env += fmt.Sprintf("ExternalOSRepoPassword=%s ", clusterConf.Spec.OSRepos.RepoPassword)
	env += fmt.Sprintf("ExternalOSRepoUrls='%s' ", strings.Join(clusterConf.Spec.OSRepos.RepoURLs, `'"'","'"'`))
	env += fmt.Sprintf("OSRepoMode=%s ", clusterConf.Spec.OSRepos.AccessType)
	env += fmt.Sprintf("IsoIdentifier=%s ", clusterConf.Spec.OSRepos.IsoIdentifier)
	return env
}

func (p *Provisioner) RenderAirGapFolderEnvExport(clusterConf clusterconfig.ClusterConfig) string {
	env := ""
	env += fmt.Sprintf("OfflineFolder=%s ", quoteArtifactPath(clusterConf.Spec.FullPackagePath))
	return env
}

func (p *Provisioner) RenderCommonEnvExport(cc clusterconfig.KubeanClusterConfig, clusterConf clusterconfig.ClusterConfig, globalArgs *cmddef.GlobalFlags, commonArgs *cmddef.CommonFlags, cmd cmddef.TopLevelCMD, installAppArgs *cmddef.InstallAppFlags, importAddonArgs *cmddef.ImportAddonFlags) string {
	env := ""
	if commonArgs.IsSerial {
		env += "SCHED_ENABLED=0 "
	}
	env += fmt.Sprintf("SCHED_MAX_RUNNERS=%d ", commonArgs.MaxTasks)

	if len(cc.NodeList) == 1 {
		globalArgs.IsMiniReplicas = true
	}
	env += fmt.Sprintf("MultiArchMode=%v ", commonArgs.IsMultiArch)
	env += fmt.Sprintf("MinimizedReplicas=%v ", globalArgs.IsMiniReplicas)
	env += fmt.Sprintf("DebugMode=%v ", globalArgs.IsDebug)
	env += fmt.Sprintf("StepSequence=\"%v\" ", globalArgs.StepSequence)
	env += fmt.Sprintf("TotalSteps=%d ", len(p.steps))
	env += fmt.Sprintf("IsOnUpgrade=%t ", len(strings.TrimSpace(commonArgs.UpgradeSequence)) != 0)
	env += fmt.Sprintf("UpgradeSequence=%s ", commonArgs.UpgradeSequence)
	env += fmt.Sprintf("ClusterConfigFile=%v ", commonArgs.ClusterConf)
	env += fmt.Sprintf("InstallationMode=%v ", cmd)
	env += fmt.Sprintf("KubeanVersion=%v ", clusterConf.Spec.KubeanVersion)
	env += fmt.Sprintf("ClusterName=%s ", clusterConf.Spec.ClusterName)
	env += fmt.Sprintf("UseOriginalRepo=%v ", commonArgs.UseOriginalRepo)

	env += fmt.Sprintf("LoadBalancer=%s ", clusterConf.Spec.LoadBalancer.Type)
	env += fmt.Sprintf("SourceIP=%s ", clusterConf.Spec.LoadBalancer.SourceIP)
	env += fmt.Sprintf("BootstraperNodeIP=%s ", cc.BootstraperNodeIP)
	env += fmt.Sprintf("UseExternalDNSServer=%v ", clusterconfig.UseExternalDNSServer)

	env += fmt.Sprintf("MasterNodeHA=%v ", len(cc.MasterNodes) >= 3)
	env += fmt.Sprintf("KindIPFamily=%s ", clusterConf.Spec.TinderKind.IPFamily)
	env += fmt.Sprintf("KindExternalIpPort=%s ", installAppArgs.KindExternalIP)
	env += fmt.Sprintf("TargetPlatform=%s ", installAppArgs.TargetPlatform)
	env += fmt.Sprintf("K8SVersion=%s ", clusterConf.Spec.K8SVersion)

	env += fmt.Sprintf("AddonMultiArchPath=%s ", importAddonArgs.AddonPath)

	// The embedded version file may end with a newline.  A literal newline here
	// splits the single `export ...` command and prevents every following value
	// (offline paths, repositories and Kind config) from reaching the script.
	env += fmt.Sprintf("InstallerVersion=%s ", strings.TrimSpace(version.InstallerVersion))

	if commonArgs.UpdateGlobalKubeconf {
		env += fmt.Sprintf("StepSequence=%v ", cmddef.StepKubeanInstallGlobalCluster)
		env += "UpdateKubeconfImmediately=true "
	}
	env += fmt.Sprintf("UpdateKindClusterCertScript=%s ", p.updateKindClusterCertScript)
	if commonArgs.UpdateKindCerts {
		env += fmt.Sprintf("StepSequence=%v ", cmddef.StepKindPrepareCluster)
		env += "UpdateKindCertsImmediately=true "
	}
	return env
}

func (p *Provisioner) PrepareKindConfig(clusterConf clusterconfig.ClusterConfig, KindConfigFile string) error {
	kindConf, err := p.KindConfigRender(clusterConf.Spec.TinderKind)
	if err != nil {
		return err
	}
	if err := os.WriteFile(KindConfigFile, []byte(kindConf), 0666); err != nil {
		return err
	}
	return nil
}

func (p *Provisioner) PrepareKubeanConfig(cc clusterconfig.KubeanClusterConfig, KubeanConfFile string) error {
	// KuBean config Yaml
	kubeanConf, err := p.KubeanConfigRender(&cc)
	if err != nil {
		return err
	}
	if err := os.WriteFile(KubeanConfFile, []byte(kubeanConf), 0666); err != nil {
		return err
	}
	return nil
}

func (p *Provisioner) PrepareCustomShellPath(globalArgs *cmddef.GlobalFlags) (string, error) {
	if len(globalArgs.CustomShellPath) > 0 {
		if _, err := os.Stat(globalArgs.CustomShellPath); err != nil {
			return "", err
		}
		fmt.Printf("[NOTE] Use customized script , path=%v\n", globalArgs.CustomShellPath)
		// Override the Script with specified customizedScriptPath
		return globalArgs.CustomShellPath, nil
	}
	return "", nil
}

func (p *Provisioner) PrepareWholeScriptFile(commonArgs *cmddef.CommonFlags, WholeScriptFile string) error {
	if commonArgs.IsDryRun {
		fmt.Printf("%s\n", p.combinedScript)
		return fmt.Errorf("dryrun")
	}

	if err := os.WriteFile(WholeScriptFile, []byte(p.combinedScript), 0666); err != nil {
		return err
	}
	return nil
}

func additionalSSLSubjectAltName(info string) string {
	// "subjectAltName=DNS:1.1.1.1,DNS:my_domain.com"
	if len(info) == 0 {
		return ""
	}
	domains := strings.Split(info, ",")
	var result []string
	for _, domain := range domains {
		result = append(result, "DNS:"+domain)
	}
	resultStr := strings.Join(result, ",")
	return "," + resultStr
}

func StringToBase64(str string) string {
	return base64.StdEncoding.EncodeToString([]byte(str))
}

func (p *Provisioner) writeUpdateKindClusterCertScript() (path string, err error) {
	tmpFile, err := os.CreateTemp("", "*")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(tmpFile.Name(), scripts.UpdateKindClusterCertScript, 0o755); err != nil {
		return "", err
	}
	return tmpFile.Name(), nil
}

func enableNodeSysctlTuning(kubeanConfig string) (bool, error) {
	if len(kubeanConfig) == 0 {
		return false, nil
	}

	var data map[string]interface{}

	err := yaml.Unmarshal([]byte(kubeanConfig), &data)
	if err != nil {
		return false, fmt.Errorf("failed to parse YAML: %v", err)
	}

	if val, ok := data["node_sysctl_tuning"]; ok {
		if boolVal, ok := val.(bool); ok && boolVal {
			return true, nil
		}
	}

	return false, nil
}
