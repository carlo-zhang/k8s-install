package clusterconfig

import (
	"fmt"
	"k8s-install/pkg/cmddef"
	"k8s-install/pkg/utils"
	"os"
	"os/exec"
	"strings"
)

var (
	repoTypeMapping = map[string]string{
		"centos":    "centos",
		"redhat":    "centos",
		"rocky":     "centos",
		"kylin":     "centos",
		"uos":       "centos",
		"tencent":   "centos",
		"ubuntu":    "ubuntu",
		"debian":    "debian",
		"openeuler": "centos",
		"oracle":    "centos",
		"bigcloud":  "centos",
	}
	osRepoTemplates = map[string][]string{
		"centos_7": {
			`%s/kubean/centos/\$releasever/os/\$basearch`,
			`%s/kubean/centos-iso/\$releasever/os/\$basearch`,
		},
		"redhat_7Server": {
			`%s/kubean/redhat/\$releasever/os/\$basearch`,
			`%s/kubean/redhat-iso/\$releasever/os/\$basearch`,
		},
		"redhat_8": {
			`%s/kubean/redhat/\$releasever/os/\$basearch`,
			`%s/kubean/redhat-iso/\$releasever/os/\$basearch/AppStream`,
			`%s/kubean/redhat-iso/\$releasever/os/\$basearch/BaseOS`,
		},
		"redhat_9": {
			`%s/kubean/redhat/\$releasever/os/\$basearch`,
			`%s/kubean/redhat-iso/\$releasever/os/\$basearch/AppStream`,
			`%s/kubean/redhat-iso/\$releasever/os/\$basearch/BaseOS`,
		},
		"rocky_8_minimal": {
			`%s/kubean/rocky/\$releasever/os/\$basearch`,
			`%s/kubean/rocky-iso/\$releasever/os/\$basearch/Minimal`,
			`%s/kubean/rocky-iso/\$releasever/os/\$basearch/BaseOS`,
		},
		"rocky_8_dvd": {
			`%s/kubean/rocky/\$releasever/os/\$basearch`,
			`%s/kubean/rocky-iso/\$releasever/os/\$basearch/AppStream`,
			`%s/kubean/rocky-iso/\$releasever/os/\$basearch/BaseOS`,
		},
		"rocky_9": {
			`%s/kubean/rocky/\$releasever/os/\$basearch`,
			`%s/kubean/rocky-iso/\$releasever/os/\$basearch/BaseOS`,
			`%s/kubean/rocky-iso/\$releasever/os/\$basearch/AppStream`,
		},
		"kylin_10sp2": {
			`%s/kubean/kylin/\$releasever/sp2/os/\$basearch`,
			`%s/kubean/kylin-iso/\$releasever/sp2/os/\$basearch`,
		},
		"kylin_10sp3": {
			`%s/kubean/kylin/\$releasever/sp3/os/\$basearch`,
			`%s/kubean/kylin-iso/\$releasever/sp3/os/\$basearch`,
		},
		"kylin_112503": {
			`%s/kubean/kylin/\$releasever/2503/os/\$basearch`,
			`%s/kubean/kylin-iso/\$releasever/2503/os/\$basearch`,
		},
		"bigcloud_2110": {
			`%s/kubean/bigcloud/2110/os/\$basearch`,
			`%s/kubean/bigcloud-iso/2110/os/\$basearch`,
		},
		"uos_20": {
			`%s/kubean/uos/\$releasever/os/\$basearch`,
			`%s/kubean/uos-iso/\$releasever/os/\$basearch/AppStream`,
			`%s/kubean/uos-iso/\$releasever/os/\$basearch/BaseOS`,
		},
		"oracle_8": {
			//`%s/kubean/oracle/\$releasever/os/\$basearch`, //oracle-8的iso不缺少包，之所以准备os-pkgs-oracle-8是为了保持代码逻辑的统一
			`%s/kubean/oracle-iso/\$releasever/os/\$basearch/AppStream`,
			`%s/kubean/oracle-iso/\$releasever/os/\$basearch/BaseOS`,
		},
		"oracle_9": {
			`%s/kubean/oracle/\$releasever/os/\$basearch`,
			`%s/kubean/oracle-iso/\$releasever/os/\$basearch/AppStream`,
			`%s/kubean/oracle-iso/\$releasever/os/\$basearch/BaseOS`,
		},
		"tencent_3.1": {
			`%s/kubean/tencent/3.1/os/\$basearch`,
			`%s/kubean/tencent/3.1/os/\$basearch/modules`,
			`%s/kubean/tencent-iso/3/os/\$basearch/BaseOS`,
		},
		"openeuler_22.03": {
			`%s/kubean/openeuler/22.03/os/\$basearch`,
			`%s/kubean/openeuler-iso/22.03/os/\$basearch`,
		},
		"ubuntu_bionic": {
			`deb [trusted=yes] %s/kubean/ubuntu bionic main`,
			`deb [trusted=yes] %s/kubean/ubuntu-iso bionic main restricted`,
		},
		"ubuntu_focal": {
			`deb [trusted=yes] %s/kubean/ubuntu focal main`,
			`deb [trusted=yes] %s/kubean/ubuntu-iso focal main restricted`,
		},
		"ubuntu_jammy": {
			`deb [trusted=yes] %s/kubean/ubuntu jammy main`,
			`deb [trusted=yes] %s/kubean/ubuntu-iso jammy main restricted`,
		},
		"ubuntu_noble": {
			`deb [trusted=yes] %s/kubean/ubuntu noble main`,
			`deb [trusted=yes] %s/kubean/ubuntu-iso noble main restricted`,
		},
	}
)

// RepoConfig OS Packages Repo Config
type RepoConfig struct {
	GenericValidator
	AccessType            ResourceAccessType `default:"official-service" yaml:"type"`
	IsoPath               string             `yaml:"isoPath"`
	OSPackagePath         string             `yaml:"osPackagePath"`
	RepoType              string             `yaml:"externalRepoType"`
	RepoURLs              []string           `yaml:"externalRepoURLs"`
	RepoUsername          string             `yaml:"externalRepoUsername"`
	RepoPassword          string             `yaml:"externalRepoPassword"`
	RepoEndpoint          string             `yaml:"externalRepoEndpoint"`
	SkipValidateOSPackage bool               `yaml:"skipValidateOSPackage"`
	IsoIdentifier         string
}

func (repoConfig *RepoConfig) PreValidate(cc *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	if cmd == cmddef.ImportArtifact {
		importArtifactArgs, err := utils.ExtractFlags[cmddef.ImportArtifactFlags](flags)
		if err != nil {
			return err
		}
		commonFlags, err := utils.ExtractFlags[cmddef.CommonFlags](flags)
		if err != nil {
			return err
		}
		if len(commonFlags.ClusterConf) == 0 {
			repoConfig.AccessType = Builtin
		}
		repoConfig.IsoPath = importArtifactArgs.ISOPath
		repoConfig.OSPackagePath = importArtifactArgs.OSPkgsPath
		return nil
	}
	if repoConfig.AccessType == "" {
		repoConfig.AccessType = OfficialService
	}
	return nil
}

func (repoConfig *RepoConfig) Validate(cc *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	locator := "osRepos"
	accessType := repoConfig.AccessType
	if accessType != Builtin && accessType != OfficialService && accessType != External && accessType != None {
		return fmt.Errorf("%s.type must be one of [%s, %s, %s, %s]", locator, OfficialService, Builtin, External, None)
	}
	if accessType == OfficialService {
		return nil
	}

	commonFlags, err := utils.ExtractFlags[cmddef.CommonFlags](flags)
	if err != nil {
		return err
	}
	if accessType == Builtin && cmddef.GetClusterOpsMode(cmd, &commonFlags) == cmddef.Install {
		if repoConfig.IsoPath == "" {
			return throwMustSetError(fmt.Sprintf("%s.isoPath", locator), accessType)
		}
		if repoConfig.OSPackagePath == "" {
			return throwMustSetError(fmt.Sprintf("%s.osPackagePath", locator), accessType)
		}
	}

	if accessType == External && cmd != cmddef.ImportArtifact {
		if repoConfig.RepoType == "" && repoConfig.OSPackagePath == "" {
			return throwMustSetError(fmt.Sprintf("%s.externalRepoType", locator)+" or "+fmt.Sprintf("%s.osPackagePath", locator), accessType)
		}
		if repoConfig.RepoType != "" && repoConfig.OSPackagePath != "" {
			return throwMustNotSetError(fmt.Sprintf("%s.externalRepoType", locator)+" or "+fmt.Sprintf("%s.osPackagePath", locator), accessType)
		}
		if repoConfig.RepoType != "" {
			if len(repoConfig.RepoURLs) == 0 {
				return throwMustSetError(fmt.Sprintf("%s.externalRepoURLs", locator), accessType)
			}
		}
		if repoConfig.OSPackagePath != "" {
			if repoConfig.IsoPath == "" {
				return throwMustSetError(fmt.Sprintf("%s.isoPath", locator), accessType)
			}
			if repoConfig.RepoEndpoint == "" {
				return throwMustSetError(fmt.Sprintf("%s.externalRepoEndpoint", locator), accessType)
			}
			if repoConfig.RepoUsername == "" {
				return throwMustSetError(fmt.Sprintf("%s.externalRepoUsername", locator), accessType)
			}
			if repoConfig.RepoPassword == "" {
				return throwMustSetError(fmt.Sprintf("%s.externalRepoPassword", locator), accessType)
			}
		}
	}

	if repoConfig.IsoPath != "" {
		s, err := os.Stat(repoConfig.IsoPath)
		if err != nil && !os.IsExist(err) {
			return fmt.Errorf("path for %s.isoPath do not exist", locator)
		}
		if s.IsDir() {
			return fmt.Errorf("path for %s.isoPath must not be a directory", locator)
		}
	}
	if repoConfig.OSPackagePath != "" {
		s, err := os.Stat(repoConfig.OSPackagePath)
		if err != nil {
			return err
		}
		if s.IsDir() {
			return fmt.Errorf("path for %s.osPackagePath must be a compressed tarball file", locator)
		}
	}
	return nil
}

func (repoConfig *RepoConfig) PostValidate(cc *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	if repoConfig.OSPackagePath == "" {
		if repoConfig.AccessType == External && len(repoConfig.RepoURLs) != 0 && len(repoConfig.RepoPassword) == 0 { // 在使用外部yum repo仓库时，尝试将localService里的yumReo修正其OSRepoEndpoint
			if fixedRepoEndpoint := fixRepoEndpointWhenUseExternalRepoURLs(repoConfig.RepoURLs); len(fixedRepoEndpoint) != 0 {
				repoConfig.RepoEndpoint = fixedRepoEndpoint
			}
		}
		return nil
	}
	if repoConfig.AccessType == Builtin || repoConfig.AccessType == External {
		if repoConfig.AccessType == External && repoConfig.RepoEndpoint == "" {
			return nil
		}
		// automatically detect repo
		path, err := utils.ExtractFileFromTarGz(repoConfig.OSPackagePath, "os-pkgs/os-pkgs-amd64.tar.gz")
		if err != nil {
			return fmt.Errorf("%s may nonexistent or broken. %w", repoConfig.OSPackagePath, err)
		}
		defer os.Remove(path)
		contents, err := utils.ListTarGzContents(path)
		if err != nil {
			return err
		}
		endpoint := fmt.Sprintf("http://%s:%d", cc.Spec.BootstrapNode, cc.Spec.TinderKind.MinioServerPort)
		if repoConfig.AccessType == External {
			endpoint = repoConfig.RepoEndpoint
		}
		if repoConfig.AccessType == Builtin {
			repoConfig.RepoEndpoint = endpoint
		}
		for _, content := range contents {
			slashCount, parts := strings.Count(content, "/"), strings.Split(content, "/")
			if slashCount == 4 {
				distro, version := parts[1], parts[2]
				extra := ""
				if distro == "ubuntu" || distro == "debian" {
					version = parts[3]
				}
				if distro == "kylin" {
					version = fmt.Sprintf("%s%s", parts[2], parts[3])
				}
				if distro == "rocky" && version == "8" {
					err = exec.Command("/bin/sh", "-c", "mount -o loop,ro "+repoConfig.IsoPath+" /mnt && test -d /mnt/AppStream").Run()
					defer func() {
						if err := exec.Command("umount", "/mnt").Run(); err != nil {
							fmt.Printf("Failed to unmount /mnt: %v", err)
						}
					}()
					if err != nil {
						extra = "_minimal"
					} else {
						extra = "_dvd"
					}
				}
				repoConfig.RepoType = repoTypeMapping[distro]
				repoConfig.IsoIdentifier = fmt.Sprintf("%s_%s%s", distro, version, extra)
				repoConfig.RepoURLs = utils.Aprintf(osRepoTemplates[repoConfig.IsoIdentifier], endpoint)
				break
			}
		}
	}
	return nil
}
