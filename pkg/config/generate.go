package config

import (
	"bufio"
	_ "embed"
	"encoding/base64"
	"fmt"
	"k8s-install/pkg/cmddef"
	"os"
	"os/exec"
	"strings"
	"text/template"

	"github.com/lithammer/dedent"
	"github.com/pkg/errors"
)

// 支持测试mock
var execCommand = exec.Command

//go:embed clusterConfig.yml.tpl
var clusterConfigTemplate string

type Data map[string]interface{}

// GenConfFlags defines the parameters of cluster configuration.
type GenConfFlags struct {
	InstallMode cmddef.TopLevelCMD
	AccessType  string
	OutputPath  string
	MasterCount int16
	WorkerCount int16
	MasterNode  []struct{}
	WorkerNode  []struct{}
}

func (opt *GenConfFlags) validate() error {
	if opt.InstallMode == "" || opt.AccessType == "" {
		return fmt.Errorf("the parameter(install-mode, access-type) cannot be null")
	}
	if opt.InstallMode != cmddef.ClusterCreate {
		return fmt.Errorf("install mode must be cluster-create")
	}
	if opt.AccessType != "builtin" {
		return fmt.Errorf("access type must be builtin")
	}
	if len(opt.MasterNode) == 0 {
		return fmt.Errorf("the master nodes cannot be 0 in `cluster-create` mode")
	}
	return nil
}

// IsExist verify that the specified path exists (tool function)
func IsExist(path string) bool {
	_, err := os.Stat(path)
	if err != nil {
		if os.IsExist(err) {
			return true
		}
		if os.IsNotExist(err) {
			return false
		}
		return false
	}
	return true
}

// Render text template with given `vars` Render-context (tool function)
func Render(tmpl *template.Template, vars map[string]interface{}) (string, error) {

	var buf strings.Builder

	if err := tmpl.Execute(&buf, vars); err != nil {
		return "", errors.Wrap(err, "Failed to render template")
	}
	return buf.String(), nil
}

// GenerateCluster is used to generate cluster configuration content.
func GenerateCluster(opt *GenConfFlags) (string, error) {
	opt.MasterNode = make([]struct{}, opt.MasterCount)
	opt.WorkerNode = make([]struct{}, opt.WorkerCount)
	if err := opt.validate(); err != nil {
		return "", errors.Wrap(err, "Parameter validation failure")
	}
	clusterTempl := template.Must(template.New("Cluster").Parse(dedent.Dedent(clusterConfigTemplate)))
	return Render(clusterTempl, Data{
		"Options": opt,
	})
}

// GenerateClusterConfig is used to generate cluster configuration file
func GenerateClusterConfig(options *GenConfFlags) error {
	ClusterObjStr, err := GenerateCluster(options)
	if err != nil {
		return errors.Wrap(err, "Failed to generate cluster config")
	}
	ClusterObjStrBase64 := base64.StdEncoding.EncodeToString([]byte(ClusterObjStr))

	if options.OutputPath != "" {
		if !CheckConfigFileStatus(options.OutputPath) {
			return nil // 用户选择不覆盖，直接返回
		}
		cmdStr := fmt.Sprintf("echo %s | base64 -d > %s", ClusterObjStrBase64, options.OutputPath)
		output, err := execCommand("/bin/sh", "-c", cmdStr).CombinedOutput()
		if err != nil {
			return errors.Wrap(errors.WithStack(err), fmt.Sprintf("Failed to write config to %s: %s", options.OutputPath, strings.TrimSpace(string(output))))
		}
		fmt.Println("Generate cluster config template successfully")
	} else {
		cmd := fmt.Sprintf("echo %s | base64 -d", ClusterObjStrBase64)
		out, err := execCommand("/bin/sh", "-c", cmd).Output()
		if err != nil {
			return err
		}
		fmt.Printf("---\n%s\n", out)
	}
	return nil
}

// CheckConfigFileStatus is used to check the status of cluster configuration file.
func CheckConfigFileStatus(path string) bool {
	if IsExist(path) {
		reader := bufio.NewReader(os.Stdin)
	Loop:
		for {
			fmt.Printf("%s already exists. Are you sure you want to overwrite this config template? [yes/no]: ", path)
			input, _ := reader.ReadString('\n')
			input = strings.TrimSpace(input)

			if input != "" {
				switch input {
				case "yes":
					break Loop
				case "no":
					return false
				}
			}
		}
	}
	return true
}
