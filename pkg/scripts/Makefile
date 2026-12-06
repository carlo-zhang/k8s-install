SHELL := /bin/bash

renderScriptv2: downloadScripts
	bash gen_script.sh ScriptTemplate.sh WholeScripts.go scripts WholeScripts

downloadScripts:
	@kubean_version=$${KUBEAN_VERSION:-v0.34.2}; \
	curl -Lo ./import_iso.sh https://files.m.daocloud.io/github.com/kubean-io/kubean/releases/download/$$kubean_version/import_iso.sh; \
	sed '/BASH_SOURCE/,+8 d' import_iso.sh > import_iso.sh.tmp && mv -f import_iso.sh.tmp import_iso.sh;

clean:
	rm -f kubeanConfig.go kindConfig.go WholeScripts.go import_iso.sh
