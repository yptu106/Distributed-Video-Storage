// Lab 8: Implement a network video content service (server)

package storage

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"tritontube/internal/proto"

	"google.golang.org/protobuf/types/known/emptypb"
)

// Implement a network video content service (server)
type StorageServer struct {
	proto.UnimplementedStorageServiceServer
	baseDir string
}

func NewStorageServer(baseDir string) (*StorageServer, error) {
	// Create the directory if it doesn't exist
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create storage directory: %w", err)
	}

	return &StorageServer{baseDir: baseDir}, nil
}

// Implement the methods for the storage server
func (s *StorageServer) StoreFile(ctx context.Context, req *proto.StoreFileRequest) (*emptypb.Empty, error) {
	dirPath := filepath.Join(s.baseDir, req.VideoId)
 
	// ensure the directory exists
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return nil, err
	}

	filePath := filepath.Join(dirPath, req.FileName)

	// write the bytes to the disk
	if err := os.WriteFile(filePath, req.Data, 0644); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

func (s *StorageServer) FetchFile(ctx context.Context, req *proto.FetchFileRequest) (*proto.FetchFileResponse, error) {
	filePath := filepath.Join(s.baseDir, req.VideoId, req.FileName)

	// read the file from disk
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}

	return &proto.FetchFileResponse{Data: data}, nil
}

func (s *StorageServer) ListFiles(ctx context.Context, _ *emptypb.Empty) (*proto.ListFilesResponse, error) {
	var keys []string

	err := filepath.WalkDir(s.baseDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		// Get the relative path from the base directory
		rel, err := filepath.Rel(s.baseDir, path)
		if err != nil {
			return err
		}
		// Append the relative path to the keys list
		keys = append(keys, rel)
		return nil
	})

	if err != nil {
		return nil, err
	}
	return &proto.ListFilesResponse{Keys: keys}, nil
}

func (s *StorageServer) DeleteFile(ctx context.Context, req *proto.DeleteFileRequest) (*emptypb.Empty, error) {
	filePath := filepath.Join(s.baseDir, req.VideoId, req.FileName)

	// remove the file from disk
	if err := os.Remove(filePath); err != nil {
		return nil, err
	}

	// Check if the directory is empty and remove it if so
	dirPath := filepath.Join(s.baseDir, req.VideoId)
	_ = os.Remove(dirPath) // Ignore error if directory is not empty

	return &emptypb.Empty{}, nil
}