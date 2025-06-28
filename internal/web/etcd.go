// Lab 9: Implement a distributed video metadata service

package web

import (
	"context"
	"fmt"
	"strings"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
)

type EtcdVideoMetadataService struct {
	client *clientv3.Client
}

func NewEtcdVideoMetadataService(endpoints []string) (*EtcdVideoMetadataService, error) {
	client, err := clientv3.New(clientv3.Config{
		Endpoints:   endpoints,
		DialTimeout: 5 * time.Second,
	})
	if err != nil {
		return nil, err
	}

	return &EtcdVideoMetadataService{client: client}, nil
}

func (s *EtcdVideoMetadataService) Read(id string) (*VideoMetadata, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// since etcd is a flat key-value store, use a key prefix to store video metadata
	key := "/videos/" + id
	resp, err := s.client.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if len(resp.Kvs) == 0 {
		return nil, fmt.Errorf("videoId %s not found", id)
	}

	timestamp, err := time.Parse(time.RFC3339, string(resp.Kvs[0].Value))
	if err != nil {
		return nil, fmt.Errorf("invalid timestamp for videoId %s", id)
	}

	return &VideoMetadata{
		Id:         id,
		UploadedAt: timestamp,
	}, nil
}

func (s *EtcdVideoMetadataService) List() ([]VideoMetadata, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// use a key prefix to list all videos
	resp, err := s.client.Get(ctx, "/videos/", clientv3.WithPrefix())
	if err != nil {
		return nil, err
	}

	var videos []VideoMetadata
	for _, kv := range resp.Kvs {
		videoId := strings.TrimPrefix(string(kv.Key), "/videos/")
		timestamp, err := time.Parse(time.RFC3339, string(kv.Value))
		if err != nil {
			continue // skip invalid entries
		}
		videos = append(videos, VideoMetadata{
			Id:         videoId,
			UploadedAt: timestamp,
		})
	}

	return videos, nil
}

func (s *EtcdVideoMetadataService) Create(videoId string, uploadedAt time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	key := "/videos/" + videoId
	value := uploadedAt.Format(time.RFC3339)

	// use a transaction to ensure atomicity
	// check if the key already exists, if not, create it
	txnResp, err := s.client.Txn(ctx).
		If(clientv3.Compare(clientv3.CreateRevision(key), "=", 0)). // Key must not exist
		Then(clientv3.OpPut(key, value)).							// If true, create
		Commit()

	if err != nil {
		return fmt.Errorf("etcd transaction failed: %w", err)
	}

	if !txnResp.Succeeded {
		return fmt.Errorf("videoId %s already exists", videoId)
	}

	return nil
}

// Uncomment the following line to ensure EtcdVideoMetadataService implements VideoMetadataService
var _ VideoMetadataService = (*EtcdVideoMetadataService)(nil)
