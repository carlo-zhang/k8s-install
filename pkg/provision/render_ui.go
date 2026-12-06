package provision

import (
	"context"
	"fmt"
	"html/template"
	"k8s-install/pkg/clusterconfig"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

/////////////////////////////////
// 临时用来渲染UI的代码
//
// TODO: use https://github.com/pbberlin/struc2frm to render HTML form from struct
/////////////////////////////////

type Item struct {
	FieldName    string
	HtmlType     string
	DefaultValue string
}
type ItemList struct {
	Items []Item
}

var htmlTemplate = `
<head>
  <script>
    function showInfo() {
        alert("温馨提示:\n你的clusterConfig 配置文件已生成在服务器端，\n文件名为my-clusterConfig.yaml,\n 请继续用命令行执行." + "!")
    }
  </script>
</head>
<body background="https://unsplash.com/photos/IM8ZyYaSW6g/download?ixid=MnwxMjA3fDB8MXxhbGx8fHx8fHx8fHwxNjYyNTQwMTg0&force=true&w=1920">
  <h1> This UI is under development.. It may not be updated timely. Sorry for your inconvenience. </h1>
  <h1> Config File Generator of Kubernetes Installer </h1>
  <form action="/render" method="post" onsubmit="showInfo()">
    <label>Cluster Kubernetes Version</label>
    <select id="k8sVer" name="k8sVer">
        <option>v1.34.7</option>
        <option>v1.23.7(unimplemented)</option>
    </select><br>

    <label>LoadBalancer method</label>
      <select id="LoadBalancer" name="LoadBalancer">
          <option>metallb</option>
          <option>cloudLB</option>
          <option>NodePort</option>
      </select><br>
    <br>
    {{range .Items}}
    <label>{{.FieldName}}</label>
    {{ if eq .HtmlType "textarea"}}
      <textarea rows="3" id="{{.FieldName}}" name="{{.FieldName}}">{{.DefaultValue}}</textarea> <br>
    {{else}}
      <input type="text" id="{{.FieldName}}" name="{{.FieldName}}" value="{{.DefaultValue}}"><br>
    {{end}}
    <br>
    {{end}}
    <input type="submit" value="Confirm">
</form>
</body>
`

var clusterConfigTemplate = `apiVersion: k8s-install.io/v1alpha1
kind: ClusterConfig
spec:
  loadBalancer: {{.LoadBalancer.Type}}
  clusterName: {{.ClusterName}}

  masterNodes: {{range .MasterNodes}}
  - nodeName: {{.NodeName}}
    ip: {{.Ip}}
    ansibleUser: "root"
    ansiblePass: {{.AnsiblePass}}
  {{- end}}

  {{if gt (len .WorkerNodes) 0}}
  workerNodes: {{range .WorkerNodes}}
  - nodeName: {{.NodeName}}
    ip: {{.Ip}}
    ansibleUser: "root"
    ansiblePass: {{.AnsiblePass}}  {{- end}}
  {{- end}}

  {{if gt (len .NTPServers) 0}}
  ntpServer: {{range .NTPServers}}
  - {{.}}   {{- end}}
  {{- end}}

  persistentRegistryDomainName: temp-registry.example.io
  imageConfig:
    imageRepository: temp-registry.example.io
    binaryRepository: http://temp-registry.example.io:9000
  repoConfig:
    # centos using CentOS, RedHat, AlmaLinux or Fedora
    # debian using Debian
    # ubuntu using Ubuntu
    repoType: centos
    dockerRepo: "http://temp-registry.example.io:9000"  # kubespray var: yum_repo | debian_repo | ubuntu_repo
    extraRepos:
      - http://temp-registry.example.io:9000/kubean/centos-iso/\$releasever/os/\$basearch
      - http://temp-registry.example.io:9000/kubean/centos/\$releasever/os/\$basearch
  k8sVersion: {{.K8SVersion}}
  network:
    cni: calico
    clusterCIDR: {{.Network.ClusterCIDR}}
    serviceCIDR: {{.Network.ServiceCIDR}}
`

// ///////////////////////////////////////
//
// ///////////////////////////////////////
func (p *Provisioner) parseNodesArray(ipList string, nodeNamePerfix string, password string, array *[]clusterconfig.KubeanHost) {
	for i, n := range strings.Split(strings.ReplaceAll(ipList, "\r\n", "\n"), "\n") {
		if len(n) == 0 {
			continue
		}
		newn := clusterconfig.KubeanHost{
			NodeName:    fmt.Sprintf("%s%d", nodeNamePerfix, i),
			Ip:          strings.ReplaceAll(n, "\n", ""),
			AnsibleUser: "root",
			AnsiblePass: password,
		}
		*array = append(*array, newn)
	}

}

func PrepareRootURLData() ItemList {
	data := ItemList{
		Items: []Item{
			{FieldName: "Cluster Name", DefaultValue: "my-cluster"},
			{FieldName: "Master Node IPs", DefaultValue: "10.6.8.222", HtmlType: "textarea"},
			{FieldName: "Worker Node IPs", DefaultValue: "10.6.8.223", HtmlType: "textarea"},
			{FieldName: "All Node Root Password", DefaultValue: "dangerous"},
			{FieldName: "ClusterCIDR", DefaultValue: "100.96.0.0/11"},
			{FieldName: "ServiceCIDR", DefaultValue: "100.64.0.0/13"},
			{FieldName: "NTPServers", DefaultValue: "ntp.ntsc.ac.cn\n192.168.101.1", HtmlType: "textarea"},
		},
	}
	return data
}

func PrepareRednerURL(p *Provisioner, w http.ResponseWriter, r *http.Request, tmpl *template.Template, srv *http.Server) {
	if r.Method == "POST" {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Failed to parse form", http.StatusBadRequest)
			return
		}
		ccfg := clusterconfig.ClusterConfig{}
		ccfg.Spec.K8SVersion = r.Form["k8sVer"][0]
		ccfg.Spec.LoadBalancer.Type = r.Form["LoadBalancer"][0]
		ccfg.Spec.ClusterName = r.Form["Cluster Name"][0]

		//FIXME: if single line of textarea without ending newline, code will panic !!

		p.parseNodesArray(r.Form["Master Node IPs"][0], "master", r.Form["All Node Root Password"][0], &ccfg.Spec.MasterNodes)
		p.parseNodesArray(r.Form["Worker Node IPs"][0], "worker", r.Form["All Node Root Password"][0], &ccfg.Spec.WorkerNodes)

		for _, n := range strings.Split(strings.ReplaceAll(r.Form["NTPServers"][0], "\r\n", "\n"), "\n") {
			if len(n) > 0 {
				ccfg.Spec.NTPServers = append(ccfg.Spec.NTPServers, n)
			}
		}

		if len(r.Form["ClusterCIDR"]) > 0 {
			ccfg.Spec.Network.ClusterCIDR = r.Form["ClusterCIDR"][0]
		}
		if len(r.Form["ServiceCIDR"]) > 0 {
			ccfg.Spec.Network.ServiceCIDR = r.Form["ServiceCIDR"][0]
		}
		tmpl, err := template.New("").Parse(clusterConfigTemplate)
		if err != nil {
			panic(err)
		}
		fp, err := os.Create("my-clusterConfig.yaml")
		if err != nil {
			panic(err)
		}
		defer fp.Close()

		err = tmpl.Execute(fp, ccfg.Spec)
		if err != nil {
			panic(err)
		}
		log.Printf("Finish sending render API......")
		// close the http server
		if err := srv.Shutdown(context.Background()); err != nil {
			// Error from closing listeners, or context timeout:
			log.Printf("HTTP server Shutdown: %v", err)
		}
		//close(finishSig)
	}
}

func (p *Provisioner) PrepareMuxHandler(mux *http.ServeMux, tmpl *template.Template, srv *http.Server) {
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if err := tmpl.Execute(w, PrepareRootURLData()); err != nil {
			http.Error(w, "Failed to execute template", http.StatusInternalServerError)
			log.Printf("Template execution error: %v", err)
		}
	})
	mux.HandleFunc("/render", func(w http.ResponseWriter, r *http.Request) {
		PrepareRednerURL(p, w, r, tmpl, srv)
	})
}

// ////////////////////////////////////////
//
//	API to render config yaml
//
// ///////////////////////////////////////
func (p *Provisioner) RenderConfig() error {
	srv := p.prepareRenderConfig()
	log.Printf("use browser to open http://IP:8081 ")
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		// Error starting or closing listener:
		log.Printf("HTTP server ListenAndServe: %v", err)
		return err
	}
	//<-finishSig
	log.Printf("Exit...")
	return nil
}

func (p *Provisioner) prepareRenderConfig() *http.Server {
	templateInstance := template.New("")
	tmpl := template.Must(templateInstance.Parse(htmlTemplate))
	//finishSig := make(chan struct{})
	mux := http.NewServeMux()
	srv := &http.Server{
		Addr:              ":8081",
		Handler:           mux,
		ReadHeaderTimeout: 30 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	p.PrepareMuxHandler(mux, tmpl, srv)
	log.Printf("use browser to open http://IP:8081 ")
	return srv
}
