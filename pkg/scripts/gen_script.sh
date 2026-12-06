#!/bin/bash
#################################
#
# Parse a go-template file, retrive the sub-templates in it, which looks like {{ template  xxxx.sh  }}
# Then create a go file, run it, to render the template.
#
##################################

entrypoint=${1-ScriptTemplate.sh}
if [ ! -f $entrypoint ];then
  echo "File $entrypoint not found!"
  exit 2
fi
FinalGoFile=${2-WholeScript.go}
GO_PACKAGE=${3-scripts}
VARNAME=${4-WholeScript}

##### Parse the script list from gotemplate: {{ template  xxxx.sh  }} ##
scripts=( $(grep -oE "template\\s\".*\.sh" $entrypoint |awk -F '"' '{print $NF}') );

##### Temp go file ######

tmpGoBase=$(mktemp /tmp/k8s-install-template.XXXXXX)
tmpGoFile="${tmpGoBase}.go"
mv "$tmpGoBase" "$tmpGoFile"
tmpShellBase=$(mktemp /tmp/k8s-install-script.XXXXXX)
tmpshellFile="${tmpShellBase}.sh"
mv "$tmpShellBase" "$tmpshellFile"

function cleanup() {
  rm -f $tmpGoFile
  rm -f $tmpshellFile
}

## trap cleanup EXIT

####### Render the go file ####
cat << EOF1 > $tmpGoFile
package main
import (
"text/template"
"os"
)
func main() {
    t, err := template.ParseFiles(
EOF1

echo "    \"$entrypoint\"," >> $tmpGoFile
for sh in ${scripts[*]};do 
	echo "    \"$sh\"," >> $tmpGoFile
done;

echo ")" >> $tmpGoFile
cat << EOF2 >> $tmpGoFile

    if err != nil { panic(err) }
    err = t.Execute(os.Stdout,"anything as Placeholder")
    if err != nil { panic(err) }
}
EOF2

###### run it ###

## go template to render a shell script
GO111MODULE=off go run $tmpGoFile > $tmpshellFile;

## turn the shell script into a go variable
cat << EOF > $FinalGoFile
package ${GO_PACKAGE} // package which this file belongs to

//define string variable of shell content
var ${VARNAME}= \`$(cat ${tmpshellFile})
\`
EOF




