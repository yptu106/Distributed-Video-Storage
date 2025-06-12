// Lab 8: Implement a network video content service (client using consistent hashing)

package web

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"
	"tritontube/internal/proto"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// NetworkVideoContentService implements VideoContentService using a network of nodes.
type NetworkVideoContentService struct {
	// map from node address (host:port) to gRPC client
	clients map[string]proto.StorageServiceClient
	// connections to each client
	conns map[string]*grpc.ClientConn
	// sorted slice of uint64 ring positions
	ringHashes []uint64
	// map from hashed position to node address
	hashToAddr map[uint64]string
	
	proto.UnimplementedVideoContentAdminServiceServer
}

func NewNetworkVideoContentService(nodeAddrs []string) (*NetworkVideoContentService, error) {
	clients := make(map[string]proto.StorageServiceClient)
	conns := make(map[string]*grpc.ClientConn)
	hashToAddr := make(map[uint64]string)
	var ringHashes []uint64

	for _, addr := range nodeAddrs {
		// loop until we can establish a connection to each node
		for {
			// establish persistent gRPC connection to each node
			conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
			if err == nil {
				conns[addr] = conn
				clients[addr] = proto.NewStorageServiceClient(conn)
				break
			}
			log.Printf("Failed to connect to node %s: %v. Retrying...", addr, err)
			time.Sleep(500 * time.Millisecond) // wait before retrying
		}
		// compute the hash for this node address and add to the ring
		nodeHash := hashStringToUint64(addr)
		ringHashes = append(ringHashes, nodeHash)
		hashToAddr[nodeHash] = addr
	}

	// sort the ring hashes for consistent hashing
	sort.Slice(ringHashes, func(i, j int) bool {
		return ringHashes[i] < ringHashes[j]
	})

	return &NetworkVideoContentService{
		clients:     clients,
		conns: 	 	 conns,
		ringHashes:  ringHashes,
		hashToAddr:  hashToAddr,
		UnimplementedVideoContentAdminServiceServer: proto.UnimplementedVideoContentAdminServiceServer{},
	}, nil
}

func (nw *NetworkVideoContentService) Write(videoId string, fileName string, data []byte) error {
	// use consistent hashing to select a node
	key := videoId + "/" + fileName
	nodeAddr, err := nw.getNodeForKey(key)
	if err != nil {
		return fmt.Errorf("failed to get node for key %s: %w", key, err)
	}

	// get the client for the selected node
	client, ok := nw.clients[nodeAddr]
	if !ok {
		return fmt.Errorf("no client found for node %s", nodeAddr)
	}

	// create a request to write the file
	request := &proto.StoreFileRequest{
		VideoId: videoId,
		FileName: fileName, 
		Data: data, 
	}

	// call the StoreFile method on the client
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err = client.StoreFile(ctx, request)
	if err != nil {
		return fmt.Errorf("failed to store file on node %s: %w", nodeAddr, err)
	}

	return nil
}

func (nw *NetworkVideoContentService) Read(videoId string, fileName string) ([]byte, error) {
	// use consistent hashing to select a node
	key := videoId + "/" + fileName
	nodeAddr, err := nw.getNodeForKey(key)
	if err != nil {
		return nil, fmt.Errorf("failed to get node for key %s: %w", key, err)
	}

	// get the client for the selected node
	client, ok := nw.clients[nodeAddr]
	if !ok {
		return nil, fmt.Errorf("no client found for node %s", nodeAddr)
	}

	// create a request to fetch the file
	request := &proto.FetchFileRequest{
		VideoId:  videoId,
		FileName: fileName,
	}

	// call the FetchFile method on the client
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	
	var response *proto.FetchFileResponse
	response, err = client.FetchFile(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch file from node %s: %w", nodeAddr, err)
	}

	return response.Data, nil
}

func hashStringToUint64(s string) uint64 {
	sum := sha256.Sum256([]byte(s))
	return binary.BigEndian.Uint64(sum[:8])
}

func (nw *NetworkVideoContentService) getNodeForKey(key string) (string, error) {
	if len(nw.ringHashes) == 0 {
		return "", fmt.Errorf("no nodes available")
	}

	// Hash the key to find the corresponding node
	hash := hashStringToUint64(key)

	// BinarySearch to find the first node >= hash (successor)
	idx := sort.Search(len(nw.ringHashes), func(i int) bool {
		return nw.ringHashes[i] >= hash
	})
	if idx == len(nw.ringHashes) {
		// If we reached the end, wrap around to the first node (circular list)
		idx = 0
	}

	// look up which node address corresponds to that ring position
	nodeHash := nw.ringHashes[idx]
	nodeAddr, exists := nw.hashToAddr[nodeHash]
	if !exists {
		return "", fmt.Errorf("no node found for hash %d", nodeHash)
	}
	return nodeAddr, nil
}

// implement UnimplementedVideoContentAdminServiceServer methods
func (nw *NetworkVideoContentService) AddNode(ctx context.Context, req *proto.AddNodeRequest) (*proto.AddNodeResponse, error) {
	nodeAddr := req.NodeAddress

	// check if the node already exists
	if _, ok := nw.clients[nodeAddr]; ok {
		return nil, fmt.Errorf("node %s already exists", nodeAddr)
	}
	
	// establish a persistent gRPC connection to the new node
	conn, err := grpc.Dial(nodeAddr, grpc.WithInsecure(), grpc.WithBlock(), grpc.WithTimeout(5*time.Second))
	if err != nil {
		return nil, fmt.Errorf("failed to dial new node %s: %w", nodeAddr, err)
	}
	nw.conns[nodeAddr] = conn
	nw.clients[nodeAddr] = proto.NewStorageServiceClient(conn)

	// add the node to the hash ring
	nodeHash := hashStringToUint64(nodeAddr)
	nw.hashToAddr[nodeHash] = nodeAddr

	nw.ringHashes = append(nw.ringHashes, nodeHash)
	sort.Slice(nw.ringHashes, func(i, j int) bool {
		return nw.ringHashes[i] < nw.ringHashes[j]
	})
	
	// identify the successor node for migration
	idx, err := findHashIndex(nw.ringHashes, nodeHash)
	if err != nil {
		log.Fatalf("BUG: nodeHash %d should be in ring but wasn't found", nodeHash)
	}
	succIdx := (idx + 1) % len(nw.ringHashes)
	succAddr := nw.hashToAddr[nw.ringHashes[succIdx]]

	// compute the range of hashes that this node will take over
	// range: (prevHash, nodeHash]
	prevIdx := (idx - 1 + len(nw.ringHashes)) % len(nw.ringHashes)
	startHash := nw.ringHashes[prevIdx]
	endHash := nw.ringHashes[idx]

	// migrate files from the successor node to the new node
	migratedFileCount, err := nw.migrateFilesInRange(ctx, succAddr, nodeAddr, startHash, endHash)
	if err != nil {
		return nil, fmt.Errorf("migration failed: %w", err)
	}

	return &proto.AddNodeResponse{MigratedFileCount: int32(migratedFileCount)}, nil
}

func (nw *NetworkVideoContentService) RemoveNode(ctx context.Context, req *proto.RemoveNodeRequest) (*proto.RemoveNodeResponse, error) {
	nodeAddr := req.NodeAddress

	// check if the node exists
	if _, ok := nw.clients[nodeAddr]; !ok {
		return nil, fmt.Errorf("node %s does not exist", nodeAddr)
	}
	
	nodeHash := hashStringToUint64(nodeAddr)

	// migrate files from that node to its succsessor node

	// identify the successor node
	fmt.Println("Identifying successor node for", nodeAddr)
	idx, err := findHashIndex(nw.ringHashes, nodeHash)
	if err != nil {
		log.Fatalf("BUG: nodeHash %d should be in ring but wasn't found", nodeHash)
	}
	succIdx := (idx + 1) % len(nw.ringHashes)
	succAddr := nw.hashToAddr[nw.ringHashes[succIdx]]

	// compute the range of hashes that this node was responsible for
	// range: (prevHash, nodeHash]
	prevIdx := (idx - 1 + len(nw.ringHashes)) % len(nw.ringHashes)
	startHash := nw.ringHashes[prevIdx]
	endHash := nw.ringHashes[idx]

	fmt.Println("Predecessor index:", prevIdx, "Current index:", idx, "Successor index:", succIdx)

	// migrate files from the node being removed to its successor
	migratedFileCount, err := nw.migrateFilesInRange(ctx, nodeAddr, succAddr, startHash, endHash)
	if err != nil {
		return nil, fmt.Errorf("migration failed: %w", err)
	}

	// remove node from the hash ring and maps
	delete(nw.hashToAddr, nodeHash)

	for i, hash := range nw.ringHashes {
		if hash == nodeHash {
			nw.ringHashes = append(nw.ringHashes[:i], nw.ringHashes[i+1:]...)
			break
		}
	}

	delete(nw.clients, nodeAddr)

	// close the gRPC connection to the node
	if conn, ok := nw.conns[nodeAddr]; ok {
		conn.Close()
		delete(nw.conns, nodeAddr)
	}

	return &proto.RemoveNodeResponse{MigratedFileCount: int32(migratedFileCount)}, nil
}

func (nw *NetworkVideoContentService) ListNodes(ctx context.Context, req *proto.ListNodesRequest) (*proto.ListNodesResponse, error) {
	nodes := make([]string, 0, len(nw.clients))
	// list by hashing order
	for _, hash := range nw.ringHashes {
		nodes = append(nodes, nw.hashToAddr[hash])
	}

	return &proto.ListNodesResponse{Nodes: nodes}, nil
}

func inRange(hash, start, end uint64) bool {
	if start < end { // linear range
		return start < hash && hash <= end 
	} else if start > end { // ring range
		return hash > start || hash <= end
	} else { // start == end, which means the range is empty
		return false
	}
}

func (nw *NetworkVideoContentService) migrateFilesInRange(
	ctx context.Context,
	srcAddr, dstAddr string,
	startHash, endHash uint64,
) (int, error) {
	srcClient, srcOk := nw.clients[srcAddr]
	dstClient, dstOk := nw.clients[dstAddr]
	if !srcOk || !dstOk {
		return 0, fmt.Errorf("one of the nodes does not exist: src=%s, dst=%s", srcAddr, dstAddr)
	}

	// list files on the source node
	resp, err := srcClient.ListFiles(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to list files on source node %s: %w", srcAddr, err)
	}

	migratedCount := 0
	for _, key := range resp.Keys {
		keyHash := hashStringToUint64(key)

		if !inRange(keyHash, startHash, endHash) {
			continue // skip files not in the range
		}

		// split the key into videoId and fileName
		parts := strings.SplitN(key, "/", 2)
		if len(parts) != 2 {
			continue // invalid key format
		}
		videoId, fileName := parts[0], parts[1]

		// read from source node
		fetchResp, err := srcClient.FetchFile(ctx, &proto.FetchFileRequest{
			VideoId:  videoId,
			FileName: fileName,
		})
		if err != nil {
			continue // skip this file if it cannot be fetched
		}

		// write to destination node
		_, err = dstClient.StoreFile(ctx, &proto.StoreFileRequest{
			VideoId:  videoId,
			FileName: fileName,
			Data:     fetchResp.Data,
		})
		if err != nil {
			continue // skip this file if it cannot be stored
		}
		migratedCount++

		// delete the file from the source node
		_, err = srcClient.DeleteFile(ctx, &proto.DeleteFileRequest{
			VideoId:  videoId,
			FileName: fileName,
		})
		if err != nil {
			log.Printf("Failed to delete file %s/%s from source node %s: %v", videoId, fileName, srcAddr, err)
			continue // skip deletion errors
		}

		log.Printf("Migrated file %s/%s from %s to %s", videoId, fileName, srcAddr, dstAddr)
	}
	return migratedCount, nil
}

func findHashIndex(ring []uint64, target uint64) (int, error) {
	for i, h := range ring {
		if h == target {
			return i, nil
		}
	}
	return -1, fmt.Errorf("hash %d not found in ring", target)
}

// Uncomment the following line to ensure NetworkVideoContentService implements VideoContentService
var _ VideoContentService = (*NetworkVideoContentService)(nil)
