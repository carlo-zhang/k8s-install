package utils

import (
	"fmt"

	"github.com/mikefarah/yq/v4/pkg/yqlib"
	logging "gopkg.in/op/go-logging.v1"
)

var (
	encoder = yqlib.NewYamlEncoder(yqlib.ConfiguredYamlPreferences)
	decoder = yqlib.NewYamlDecoder(yqlib.ConfiguredYamlPreferences)
)

func init() {
	logging.SetLevel(logging.INFO, "")
}

func MergeYaml(base string, overlay string) (string, error) {
	base, err := evaluate(`{"base": .}`, base)
	if err != nil {
		return "", err
	}
	overlay, err = evaluate(`{"overlay": .}`, overlay)
	if err != nil {
		return "", err
	}

	return evaluate(".base * .overlay", fmt.Sprintf("%s\n%s", base, overlay))
}

func evaluate(expression string, yaml string) (string, error) {
	result, err := yqlib.NewStringEvaluator().Evaluate(expression, yaml, encoder, decoder)
	if err != nil {
		return "", err
	}
	return result, nil
}
