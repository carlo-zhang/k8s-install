package clusterconfig

import (
	"fmt"
	"k8s-install/pkg/cmddef"
	"k8s-install/pkg/utils"
	"strings"
)

type ImageArtifact struct {
	GenericValidator
	AccessType                  ResourceAccessType `default:"official-service" yaml:"type"`
	ImageRepo                   string             `yaml:"externalImageRepo"`
	ImageRepoUsername           string             `yaml:"externalImageRepoUsername"`
	ImageRepoPassword           string             `yaml:"externalImageRepoPassword"`
	ChartRepoType               string             `yaml:"externalChartRepoType"`
	ChartRepo                   string             `yaml:"externalChartRepo"`
	ChartRepoUsername           string             `yaml:"externalChartRepoUsername"`
	ChartRepoPassword           string             `yaml:"externalChartRepoPassword"`
	AdditionalSSLSubjectAltName string             `yaml:"additionalSSLSubjectAltName"`
}

func (imageArtifact *ImageArtifact) PreValidate(cc *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	if cmd == cmddef.ImportArtifact {
		commonFlags, err := utils.ExtractFlags[cmddef.CommonFlags](flags)
		if err != nil {
			return err
		}
		if len(commonFlags.ClusterConf) == 0 {
			imageArtifact.AccessType = Builtin
		}
	}
	if imageArtifact.AccessType == "" {
		imageArtifact.AccessType = OfficialService
	}
	return nil
}

func (imageArtifact *ImageArtifact) Validate(cc *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	locator := "imagesAndCharts"
	if cmd != cmddef.ClusterCreate {
		return nil
	}

	accessType := imageArtifact.AccessType
	if accessType != Builtin && accessType != OfficialService && accessType != External {
		return fmt.Errorf("%s.type must be one of [%s, %s, %s]", locator, OfficialService, Builtin, External)
	}
	if accessType == External {
		if imageArtifact.ImageRepo == "" {
			return throwMustSetError(fmt.Sprintf("%s.externalImageRepo", locator), accessType)
		}
		if !strings.Contains(imageArtifact.ImageRepo, "https://") &&
			!strings.Contains(imageArtifact.ImageRepo, "http://") {
			return fmt.Errorf("%s.externalImageRepo must be start by protocal schema, e.g. https://", locator)
		}
		if len(imageArtifact.ChartRepo) != 0 {
			if !strings.Contains(imageArtifact.ChartRepo, "https://") &&
				!strings.Contains(imageArtifact.ChartRepo, "http://") {
				return fmt.Errorf("%s.externalChartRepo must be start by protocal schema, e.g. http://", locator)
			}
		}
		if imageArtifact.ImageRepoUsername != "" && imageArtifact.ImageRepoPassword == "" {
			return throwMustSetError(fmt.Sprintf("%s.externalImageRepoPassword", locator), accessType)
		}
		if imageArtifact.ImageRepoUsername == "" && imageArtifact.ImageRepoPassword != "" {
			return throwMustSetError(fmt.Sprintf("%s.externalImageRepoUsername", locator), accessType)
		}
		if cmd == cmddef.InstallApp {
			return nil
		}
		if imageArtifact.ChartRepoType != "harbor" && imageArtifact.ChartRepoType != "chartmuseum" &&
			imageArtifact.ChartRepoType != "jfrog" {
			return fmt.Errorf("%s.externalChartRepoType must be one of chartmuseum, harbor, jfrog", locator)
		}
		if imageArtifact.ChartRepo == "" {
			return throwMustSetError(fmt.Sprintf("%s.externalChartRepo", locator), accessType)
		}
		if imageArtifact.ChartRepoUsername != "" && imageArtifact.ChartRepoPassword == "" {
			return throwMustSetError(fmt.Sprintf("%s.externalChartRepoPassword", locator), accessType)
		}
		if imageArtifact.ChartRepoUsername == "" && imageArtifact.ChartRepoPassword != "" {
			return throwMustSetError(fmt.Sprintf("%s.externalChartRepoUsername", locator), accessType)
		}
	}
	return nil
}

func (imageArtifact *ImageArtifact) PostValidate(cc *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	if imageArtifact.AccessType == Builtin {
		imageArtifact.ImageRepo = fmt.Sprintf("https://%s:%d", cc.Spec.BootstrapNode, cc.Spec.TinderKind.RegistryPort)
		if strings.HasSuffix(imageArtifact.ImageRepo, ":443") { // for compatible from 080 to 090
			imageArtifact.ImageRepo = strings.ReplaceAll(imageArtifact.ImageRepo, ":443", "")
		}
		imageArtifact.ChartRepoType = "chartmuseum"
		imageArtifact.ChartRepo = fmt.Sprintf("http://%s:%d", cc.Spec.BootstrapNode, cc.Spec.TinderKind.ChartmuseumPort)
		imageArtifact.ChartRepoUsername = "rootuser"
		imageArtifact.ChartRepoPassword = "rootpass123"
	}
	return nil
}
