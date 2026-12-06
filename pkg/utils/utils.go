package utils

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"k8s-install/pkg/cmddef"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
)

func AppendFile(path, text string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(text + "\n"); err != nil {
		return err
	}
	return nil
}

func ListTarGzContents(path string) ([]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	reader, err := gzip.NewReader(file)
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	contents := make([]string, 0)
	tarReader := tar.NewReader(reader)
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		contents = append(contents, filepath.ToSlash(header.Name))
	}
	return contents, nil
}

func ExtractFileFromTarGz(tarGzFile string, targetFile string) (string, error) {
	file, err := os.Open(tarGzFile)
	if err != nil {
		return "", err
	}
	defer file.Close()

	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return "", err
	}
	defer gzipReader.Close()

	tarReader := tar.NewReader(gzipReader)

	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}

		if header.Name == targetFile {
			tempFile, err := os.CreateTemp("", "tempfile")
			if err != nil {
				return "", err
			}
			defer tempFile.Close()

			if _, err := io.Copy(tempFile, tarReader); err != nil {
				return "", err
			}
			return tempFile.Name(), nil
		}
	}

	// 如果 tar 文件中不存在目标文件，则返回错误
	return "", os.ErrNotExist
}

// PathExistsOrCreate check if path exists according to isDir, if not, create it.
func PathExistsOrCreate(path string, isDir bool) error {
	stat, err := os.Stat(path)
	if err == nil {
		if stat.IsDir() != isDir {
			return fmt.Errorf("path %s is not a directory", path)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	if isDir {
		return os.MkdirAll(path, 0755)
	}
	err = os.MkdirAll(filepath.Dir(path), 0755)
	if err != nil {
		return err
	}
	_, err = os.Create(path)
	if err != nil {
		return err
	}
	return nil
}

func Aprintf(formarts []string, a ...interface{}) []string {
	s := make([]string, 0)
	for _, format := range formarts {
		s = append(s, fmt.Sprintf(format, a...))
	}
	return s
}

// FlattenMapToString convert map to string. e.g. {"a": 1, "b": "2"} to a=1,b=2
func FlattenMapToString[T interface{}](m map[string]T) string {
	s := make([]string, 0)
	for k, v := range m {
		s = append(s, fmt.Sprintf("%s=%v", k, v))
	}
	return strings.Join(s, ",")
}

func ListDiffernce[T comparable](list1 []T, list2 []T) []T {
	diffMap := make(map[T]bool, 0)

	for _, num := range list1 {
		diffMap[num] = true
	}

	for _, num := range list2 {
		delete(diffMap, num)
	}

	difference := []T{}
	for num := range diffMap {
		difference = append(difference, num)
	}

	return difference
}

func ExtractFlags[T cmddef.AbstractFlags](flags []cmddef.AbstractFlags) (T, error) {
	for _, flag := range flags {
		if v, ok := flag.(T); ok {
			return v, nil
		}
	}
	var zeroValue T
	return zeroValue, fmt.Errorf("flag type %v missing", reflect.TypeOf(zeroValue))
}

func ExistStep(stepSequence string, step int) bool {
	for _, stepAlias := range strings.Split(stepSequence, ",") {
		if stepAlias == strconv.Itoa(step) {
			return true
		}
	}
	return false
}

// /////////////////////////////
// Get preferred outbound ip of this machine
// https://stackoverflow.com/questions/23558425/how-do-i-get-the-local-ip-address-in-go
// /////////////////////////////
func GetOutboundIP() (string, error) {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return "", err
	}
	defer conn.Close()
	localAddr := conn.LocalAddr().(*net.UDPAddr)
	return localAddr.IP.String(), nil
}
