package clusterconfig

import (
	"fmt"
	"k8s-install/pkg/cmddef"
	"k8s-install/pkg/utils"
)

type BinaryResource struct {
	GenericValidator
	AccessType   ResourceAccessType `default:"official-service" yaml:"type"`
	RepoEndpoint string             `yaml:"externalRepoEndpoint"`
	RepoUsername string             `yaml:"externalRepoUsername"`
	RepoPassword string             `yaml:"externalRepoPassword"`
}

func (binaryResource *BinaryResource) PreValidate(cc *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	if cmd == cmddef.ImportArtifact {
		commonFlags, err := utils.ExtractFlags[cmddef.CommonFlags](flags)
		if err != nil {
			return err
		}
		if len(commonFlags.ClusterConf) == 0 {
			binaryResource.AccessType = Builtin
		}
	}

	if binaryResource.AccessType == "" {
		binaryResource.AccessType = OfficialService
	}
	return nil
}

func (binaryResource *BinaryResource) Validate(cc *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	locator := "binaries"
	if cmd != cmddef.ClusterCreate {
		return nil
	}

	accessType := binaryResource.AccessType
	if accessType != Builtin && accessType != OfficialService && accessType != External {
		return fmt.Errorf("%s.type must be one of [%s, %s, %s]", locator, OfficialService, Builtin, External)
	}
	if accessType == External {
		if binaryResource.RepoEndpoint == "" {
			return throwMustSetError(fmt.Sprintf("%s.externalRepoEndpoint", locator), accessType)
		}
		if binaryResource.RepoUsername != "" && binaryResource.RepoPassword == "" {
			return throwMustSetError(fmt.Sprintf("%s.externalRepoPassword", locator), accessType)
		}
		if binaryResource.RepoUsername == "" && binaryResource.RepoPassword != "" {
			return throwMustSetError(fmt.Sprintf("%s.externalRepoUsername", locator), accessType)
		}
	}
	return nil
}

func (binaryResource *BinaryResource) PostValidate(cc *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	if binaryResource.AccessType == Builtin {
		binaryResource.RepoEndpoint = fmt.Sprintf("http://%s:%d/kubean", cc.Spec.BootstrapNode, cc.Spec.TinderKind.MinioServerPort)
	}
	if binaryResource.AccessType == External && binaryResource.RepoUsername != "" {
		binaryResource.RepoEndpoint = fmt.Sprintf("%s/kubean", binaryResource.RepoEndpoint)
	}
	return nil
}
