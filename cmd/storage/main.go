package main

import (
	"flag"
	"fmt"
	"net"
	"tritontube/internal/proto"
	"tritontube/internal/storage"

	"google.golang.org/grpc"
)

func main() {
	host := flag.String("host", "localhost", "Host address for the server")
	port := flag.Int("port", 8090, "Port number for the server")
	flag.Parse()

	// Validate arguments
	if *port <= 0 {
		panic("Error: Port number must be positive")
	}

	if flag.NArg() < 1 {
		fmt.Println("Usage: storage [OPTIONS] <baseDir>")
		fmt.Println("Error: Base directory argument is required")
		return
	}
	baseDir := flag.Arg(0)

	fmt.Println("Starting storage server...")
	fmt.Printf("Host: %s\n", *host)
	fmt.Printf("Port: %d\n", *port)
	fmt.Printf("Base Directory: %s\n", baseDir)

	// create the storage server 
	storageServer, err := storage.NewStorageServer(baseDir)
	if err != nil {
		fmt.Printf("Error creating storage server: %v\n", err)
		return
	}

	// Start the gRPC server
	lis, err := net.Listen("tcp", fmt.Sprintf("%s:%d", *host, *port))
	if err != nil {
		fmt.Printf("Error starting listener: %v\n", err)
		return
	}

	grpcServer := grpc.NewServer()
	proto.RegisterStorageServiceServer(grpcServer, storageServer)

	fmt.Printf("Storage server listening on %s:%d\n", *host, *port)
	if err := grpcServer.Serve(lis); err != nil {
		fmt.Printf("Error serving gRPC server: %v\n", err)
		return
	}
	fmt.Println("Storage server started successfully")
}