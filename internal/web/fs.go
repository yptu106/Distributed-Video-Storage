// Lab 7: Implement a local filesystem video content service

package web

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
)

// FSVideoContentService implements VideoContentService using the local filesystem.
type FSVideoContentService struct{
	baseDir string
}

func NewFSVideoContentService(contentDir string) (*FSVideoContentService, error) {
	// Create the content directory if it doesn't exist
	if err := os.MkdirAll(contentDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create content directory: %w", err)
	}

	return &FSVideoContentService{baseDir: contentDir}, nil
}

func (s *FSVideoContentService) Read(videoId string, filename string) ([]byte, error) {
	filePath := filepath.Join(s.baseDir, videoId, filename)
	data, err := os.ReadFile(filePath)
	if err != nil {
		log.Printf("failed to read file %s: %s", filePath, err)
		return nil, err
	}
	return data, nil
}

func (s *FSVideoContentService) Write(videoId string, filename string, data []byte) error {
	dirPath := filepath.Join(s.baseDir, videoId)

	// ensure the directory exists
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		log.Printf("failed to create directory %s: %s", dirPath, err)
		return err
	}

	filePath := filepath.Join(dirPath, filename)

	// write data to the file
	if err := os.WriteFile(filePath, data, 0644); err != nil {
		log.Printf("failed to write file %s: %s", filePath, err)
		return err
	}

	return nil
}

// Uncomment the following line to ensure FSVideoContentService implements VideoContentService
var _ VideoContentService = (*FSVideoContentService)(nil)
