package scripts

import _ "embed"

//-------------------------------------------------------
// Embeded String from File

//go:embed kubeanConfig.yaml
var KubeanConfigYaml string

//go:embed kindConfig.yaml
var KindConfigYaml string

//go:embed update-kind-cluster-cert.sh
var UpdateKindClusterCertScript []byte

const (
	K8S_DATA_HOME = "/var/lib/k8s-install"
	K8S_KEY_DIR   = K8S_DATA_HOME + "/keys"
)
