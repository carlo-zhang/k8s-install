package utils

import (
	"archive/tar"
	"compress/gzip"
	"k8s-install/pkg/cmddef"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPathExistsOrCreate(t *testing.T) {
	type args struct {
		path  string
		isDir bool
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
		post    func()
	}{
		{
			name: "creating a directory",
			args: args{
				path:  "/tmp/testdir",
				isDir: true,
			},
			wantErr: false,
			post: func() {
				os.RemoveAll("/tmp/testdir")
			},
		},
		{
			name: "creating a file",
			args: args{
				path:  "/tmp/testfile",
				isDir: false,
			},
			wantErr: false,
			post: func() {
				os.RemoveAll("/tmp/testfile")
			},
		},
		{
			name: "creating a file in a directory that already exists",
			args: args{
				path:  "/etc/hosts",
				isDir: false,
			},
			wantErr: false,
			post:    func() {},
		},
		{
			name: "creating a directory that is actually a file",
			args: args{
				path:  "/etc/hosts",
				isDir: true,
			},
			wantErr: true,
			post:    func() {},
		},
		{
			name: "creating a file that is actually a directory",
			args: args{
				path:  "/tmp",
				isDir: false,
			},
			wantErr: true,
			post:    func() {},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer tt.post()
			if err := PathExistsOrCreate(tt.args.path, tt.args.isDir); (err != nil) != tt.wantErr {
				t.Errorf("PathExistsOrCreate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestAppendFile(t *testing.T) {
	type args struct {
		path string
		text string
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
		post    func()
	}{
		{
			name: "append to a file that does not exist",
			args: args{
				path: "/tmp/testfile",
				text: "hello world",
			},
			post: func() {
				os.RemoveAll("/tmp/testfile")
			},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer tt.post()
			if err := AppendFile(tt.args.path, tt.args.text); (err != nil) != tt.wantErr {
				t.Errorf("AppendFile() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestExistStep(t *testing.T) {
	type args struct {
		stepSequence string
		step         int
	}
	tests := []struct {
		name string
		args args
		want bool
	}{
		{
			name: "inclusive",
			args: args{
				stepSequence: "1,2,3",
				step:         1,
			},
			want: true,
		},
		{
			name: "exclusive",
			args: args{
				stepSequence: "1,2,3",
				step:         4,
			},
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ExistStep(tt.args.stepSequence, tt.args.step); got != tt.want {
				t.Errorf("ExistStep() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestExtractFlags(t *testing.T) {
	type Flags1 struct{ cmddef.AbstractFlags }
	type Flags2 struct{ cmddef.AbstractFlags }
	flags1 := Flags1{}
	t.Run("01 inclusive", func(t *testing.T) {
		flags0, err := ExtractFlags[Flags1]([]cmddef.AbstractFlags{flags1})
		assert.Nil(t, err)
		assert.Equal(t, &flags1, &flags0)
	})

	t.Run("02 exclusive", func(t *testing.T) {
		_, err := ExtractFlags[Flags2]([]cmddef.AbstractFlags{flags1})
		assert.NotNil(t, err)
		assert.Equal(t, "flag type utils.Flags2 missing", err.Error())
	})
}

func TestGetOutboundIP(t *testing.T) {
	ip, err := GetOutboundIP()
	assert.Nil(t, err)
	assert.NotEmpty(t, ip)
	// Check if the IP is valid
	parsed := net.ParseIP(ip)
	assert.NotNil(t, parsed)
}

func TestAprintf(t *testing.T) {
	t.Run("format single string", func(t *testing.T) {
		formats := []string{"Hello, %s!"}
		result := Aprintf(formats, "World")
		assert.Equal(t, []string{"Hello, World!"}, result)
	})

	t.Run("empty formats", func(t *testing.T) {
		var formats []string
		result := Aprintf(formats, "test")
		assert.Equal(t, []string{}, result)
	})
}

func TestFlattenMapToString(t *testing.T) {
	t.Run("string map", func(t *testing.T) {
		m := map[string]string{"name": "Alice", "city": "New York"}
		result := FlattenMapToString(m)
		// 因为map是无序的，所以结果可能有两种情况
		possibleResults := []string{"name=Alice,city=New York", "city=New York,name=Alice"}
		assert.Contains(t, possibleResults, result)
	})

	t.Run("int map", func(t *testing.T) {
		m := map[string]int{"age": 30, "score": 95}
		result := FlattenMapToString(m)
		possibleResults := []string{"age=30,score=95", "score=95,age=30"}
		assert.Contains(t, possibleResults, result)
	})

	t.Run("empty map", func(t *testing.T) {
		m := map[string]string{}
		result := FlattenMapToString(m)
		assert.Equal(t, "", result)
	})
}

func TestListDiffernce(t *testing.T) {
	t.Run("int list difference", func(t *testing.T) {
		list1 := []int{1, 2, 3, 4, 5}
		list2 := []int{3, 4, 5, 6, 7}
		result := ListDiffernce(list1, list2)
		assert.ElementsMatch(t, []int{1, 2}, result)
	})

	t.Run("string list difference", func(t *testing.T) {
		list1 := []string{"apple", "banana", "cherry"}
		list2 := []string{"banana", "cherry", "date"}
		result := ListDiffernce(list1, list2)
		assert.ElementsMatch(t, []string{"apple"}, result)
	})

	t.Run("identical lists", func(t *testing.T) {
		list1 := []int{1, 2, 3}
		list2 := []int{1, 2, 3}
		result := ListDiffernce(list1, list2)
		assert.Empty(t, result)
	})

	t.Run("completely different lists", func(t *testing.T) {
		list1 := []string{"a", "b", "c"}
		list2 := []string{"d", "e", "f"}
		result := ListDiffernce(list1, list2)
		assert.ElementsMatch(t, []string{"a", "b", "c"}, result)
	})

	t.Run("empty lists", func(t *testing.T) {
		var list1, list2 []int
		result := ListDiffernce(list1, list2)
		assert.Empty(t, result)
	})
}

func TestListTarGzContents(t *testing.T) {
	// 创建一个临时的 tar.gz 文件用于测试
	tempDir, err := os.MkdirTemp("", "tar-test")
	assert.NoError(t, err)
	defer os.RemoveAll(tempDir)

	// 创建测试文件
	testFile1 := filepath.Join(tempDir, "test1.txt")
	testFile2 := filepath.Join(tempDir, "test2.txt")

	err = os.WriteFile(testFile1, []byte("test content 1"), 0644)
	assert.NoError(t, err)
	err = os.WriteFile(testFile2, []byte("test content 2"), 0644)
	assert.NoError(t, err)

	// 创建 tar.gz 文件
	tarPath := filepath.Join(tempDir, "test.tar.gz")
	tarFile, err := os.Create(tarPath)
	assert.NoError(t, err)
	defer tarFile.Close()

	gzipWriter := gzip.NewWriter(tarFile)
	defer gzipWriter.Close()

	tarWriter := tar.NewWriter(gzipWriter)
	defer tarWriter.Close()

	// 添加文件到 tar
	files := []string{testFile1, testFile2}
	for _, file := range files {
		fileInfo, err := os.Stat(file)
		assert.NoError(t, err)

		header, err := tar.FileInfoHeader(fileInfo, "")
		assert.NoError(t, err)
		header.Name = filepath.Base(file)

		err = tarWriter.WriteHeader(header)
		assert.NoError(t, err)

		fileData, err := os.ReadFile(file)
		assert.NoError(t, err)

		_, err = tarWriter.Write(fileData)
		assert.NoError(t, err)
	}

	tarWriter.Close()
	gzipWriter.Close()

	t.Run("list tar.gz contents", func(t *testing.T) {
		contents, err := ListTarGzContents(tarPath)
		assert.NoError(t, err)
		assert.ElementsMatch(t, []string{"test1.txt", "test2.txt"}, contents)
	})

	t.Run("non-existent file", func(t *testing.T) {
		_, err := ListTarGzContents("/non/existent/file.tar.gz")
		assert.Error(t, err)
	})

	t.Run("invalid tar.gz file", func(t *testing.T) {
		invalidFile := filepath.Join(tempDir, "invalid.tar.gz")
		err := os.WriteFile(invalidFile, []byte("invalid content"), 0644)
		assert.NoError(t, err)

		_, err = ListTarGzContents(invalidFile)
		assert.Error(t, err)
	})
}

func TestExtractFileFromTarGz(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "extract-test")
	assert.NoError(t, err)
	defer os.RemoveAll(tempDir)

	testFile1 := filepath.Join(tempDir, "test1.txt")
	testFile2 := filepath.Join(tempDir, "test2.txt")

	err = os.WriteFile(testFile1, []byte("test content 1"), 0644)
	assert.NoError(t, err)
	err = os.WriteFile(testFile2, []byte("test content 2"), 0644)
	assert.NoError(t, err)

	tarPath := filepath.Join(tempDir, "test.tar.gz")
	tarFile, err := os.Create(tarPath)
	assert.NoError(t, err)
	defer tarFile.Close()

	gzipWriter := gzip.NewWriter(tarFile)
	defer gzipWriter.Close()

	tarWriter := tar.NewWriter(gzipWriter)
	defer tarWriter.Close()

	files := []string{testFile1, testFile2}
	for _, file := range files {
		fileInfo, err := os.Stat(file)
		assert.NoError(t, err)

		header, err := tar.FileInfoHeader(fileInfo, "")
		assert.NoError(t, err)
		header.Name = filepath.Base(file)

		err = tarWriter.WriteHeader(header)
		assert.NoError(t, err)

		fileData, err := os.ReadFile(file)
		assert.NoError(t, err)

		_, err = tarWriter.Write(fileData)
		assert.NoError(t, err)
	}

	tarWriter.Close()
	gzipWriter.Close()

	t.Run("extract existing file", func(t *testing.T) {
		extractedPath, err := ExtractFileFromTarGz(tarPath, "test1.txt")
		assert.NoError(t, err)
		defer os.Remove(extractedPath)

		content, err := os.ReadFile(extractedPath)
		assert.NoError(t, err)
		assert.Equal(t, "test content 1", string(content))
	})

	t.Run("extract non-existent file", func(t *testing.T) {
		_, err := ExtractFileFromTarGz(tarPath, "non-existent.txt")
		assert.Equal(t, os.ErrNotExist, err)
	})

	t.Run("extract from non-existent tar.gz", func(t *testing.T) {
		_, err := ExtractFileFromTarGz("/non/existent/file.tar.gz", "test.txt")
		assert.Error(t, err)
	})

	t.Run("extract from invalid tar.gz", func(t *testing.T) {
		invalidFile := filepath.Join(tempDir, "invalid.tar.gz")
		err := os.WriteFile(invalidFile, []byte("invalid content"), 0644)
		assert.NoError(t, err)

		_, err = ExtractFileFromTarGz(invalidFile, "test.txt")
		assert.Error(t, err)
	})
}
