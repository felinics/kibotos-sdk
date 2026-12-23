// Package contract reads the four published contracts and tells what they
// allow. Everything the server knows about names, limits and shapes that is
// not generated comes from here.
package contract

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
)

// The contracts an operation can belong to, as the report names them.
const (
	V1      = "v1"
	Files   = "files"
	RPC     = "rpc"
	Service = "service"
)

// Contracts are the files in contracts/.
type Contracts struct {
	V1      *Document
	Files   *Document
	Methods []string // such as "ProcessService/Start"
	Service *Channel
}

// Load reads the contracts below dir.
func Load(dir string) (*Contracts, error) {
	v1, err := loadDocument(filepath.Join(dir, "v1.yaml"))
	if err != nil {
		return nil, err
	}
	files, err := loadDocument(filepath.Join(dir, "dataplane", "openapi.yaml"))
	if err != nil {
		return nil, err
	}
	methods, err := loadMethods(filepath.Join(dir, "dataplane", "descriptor.binpb"))
	if err != nil {
		return nil, err
	}
	service, err := loadChannel(filepath.Join(dir, "dataplane", "asyncapi.yaml"))
	if err != nil {
		return nil, err
	}
	return &Contracts{V1: v1, Files: files, Methods: methods, Service: service}, nil
}

// Find looks for the contracts directory of this repository, first upwards
// from the working directory, then next to the source this program was built
// from.
func Find() (string, error) {
	var starts []string
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if _, source, _, ok := runtime.Caller(0); ok {
		starts = append(starts, filepath.Dir(source))
	}
	for _, dir := range starts {
		for {
			candidate := filepath.Join(dir, "contracts")
			if _, err := os.Stat(filepath.Join(candidate, "v1.yaml")); err == nil {
				return candidate, nil
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return "", errors.New("contracts/v1.yaml not found; name the directory with --contracts")
}

// loadMethods lists the RPCs of the descriptor set.
func loadMethods(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var set descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(data, &set); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var methods []string
	for _, file := range set.GetFile() {
		for _, service := range file.GetService() {
			for _, method := range service.GetMethod() {
				methods = append(methods, service.GetName()+"/"+method.GetName())
			}
		}
	}
	if len(methods) == 0 {
		return nil, fmt.Errorf("%s: no RPC methods", path)
	}
	return methods, nil
}
